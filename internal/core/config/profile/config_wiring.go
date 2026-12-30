// 把已落盘的配置/工具/规则/MCP/提示词实现接入 profile 配置加载流水线。
package profile

import (
	"context"
	"fmt"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/commands/slash"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/config/markdown"
	"github.com/linanwanttodo/TNT/internal/core/context/mcp"
	_ "github.com/linanwanttodo/TNT/internal/core/context/providers"
	"github.com/linanwanttodo/TNT/internal/core/llm/llms"
	"github.com/linanwanttodo/TNT/internal/core/promptfiles"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func init() {
	LoadTntConfigFromJSONFn = func(ctx context.Context, options JSONLoadOptions) (ConfigResult, error) {
		result, err := coreconfig.LoadTntConfigFromJson(ctx, options.IDE, options.IDESettings, options.IDEInfo, options.UniqueID, options.LLMLogger, options.OverrideConfigJson)
		if err != nil {
			return ConfigResult{}, err
		}
		return ConfigResult{
			Config:                result.Config,
			Errors:                result.Errors,
			ConfigLoadInterrupted: result.ConfigLoadInterrupted,
			ConfigName:            result.ConfigName,
		}, nil
	}
	LoadTntConfigFromYamlFn = loadTntConfigFromYaml
	MigrateJSONSharedConfigFn = coreconfig.MigrateJsonSharedConfig
	LoadRulesFn = func(ctx context.Context, ide core.IDE) (rules []core.RuleWithSource, errs []coreconfig.ConfigValidationError, err error) {
		defer func() {
			if recover() != nil {
				rules, errs, err = nil, nil, nil
			}
		}()
		rules, errs, err = markdown.LoadMarkdownRules(ctx, ide)
		if err != nil {
			return nil, errs, err
		}
		codebaseRules, codebaseErrs := markdown.LoadCodebaseRules(ctx, ide)
		return append(rules, codebaseRules...), append(errs, codebaseErrs...), nil
	}
	ApplySettingsModelsFn = func(ctx context.Context, config *core.TntConfig, ide core.IDE, uniqueID string, llmLogger core.ILLMLogger) (defaultModel string, roles map[string]string, warnings []string) {
		defer func() {
			if recover() != nil {
				defaultModel, roles, warnings = "", nil, nil
			}
		}()
		result := coreconfig.ApplySettingsModelsToConfig(ctx, config, coreconfig.ApplySettingsModelsOptions{
			IDE:       ide,
			UniqueID:  uniqueID,
			LLMLogger: llmLogger,
		})
		return result.DefaultModelName, result.ModelRoles, result.Warnings
	}
	RectifySelectedModelsFn = func(cfg *core.TntConfig, profileID, defaultModel string, modelRoles map[string]string) *core.TntConfig {
		if cfg == nil {
			return cfg
		}
		selection := &coreconfig.ModelSelectionConfig{
			ModelsByRole:        map[string][]*coreconfig.ModelInstance{},
			SelectedModelByRole: map[string]*coreconfig.ModelInstance{},
		}
		instances := map[*coreconfig.ModelInstance]core.ILLM{}
		for role, models := range cfg.ModelsByRole {
			for _, model := range models {
				if model == nil {
					continue
				}
				instance := &coreconfig.ModelInstance{
					ProviderName:           llmProviderName(model),
					UnderlyingProviderName: llmProviderName(model),
					Model:                  llmModelName(model),
					Title:                  llmTitle(model),
					ConfigurationStatus:    model.GetConfigurationStatus(),
				}
				instances[instance] = model
				selection.ModelsByRole[string(role)] = append(selection.ModelsByRole[string(role)], instance)
			}
		}
		rectified := coreconfig.RectifySelectedModelsFromGlobalContext(selection, profileID, defaultModel, modelRoles)
		if rectified == nil {
			return cfg
		}
		for role, instance := range rectified.SelectedModelByRole {
			if instance == nil {
				delete(cfg.SelectedModelByRole, core.ModelRole(role))
				continue
			}
			if model, ok := instances[instance]; ok {
				cfg.SelectedModelByRole[core.ModelRole(role)] = model
				continue
			}
			for _, candidate := range cfg.ModelsByRole[core.ModelRole(role)] {
				if candidate != nil && llmTitle(candidate) == instance.Title {
					cfg.SelectedModelByRole[core.ModelRole(role)] = candidate
					break
				}
			}
		}
		return cfg
	}
	MCPStatusesFn = func() []core.MCPServerStatus {
		statuses := mcp.MCPManagerSingletonInstance().GetStatuses()
		out := make([]core.MCPServerStatus, 0, len(statuses))
		for _, status := range statuses {
			out = append(out, status.MCPServerStatus)
		}
		return out
	}
	ConvertRuleToSlashCommandFn = func(rule core.RuleWithSource) (*core.SlashCommandWithSource, error) {
		command := slash.ConvertRuleBlockToSlashCommand(rule)
		return &command, nil
	}
	InitSlashCommandFn = func() *core.SlashCommandWithSource {
		command := promptfiles.InitSlashCommand()
		return &command
	}
	TTSSetupFn = func(ctx context.Context) error {
		util.TTSSetup()
		return nil
	}
}

// loadTntConfigFromYaml 读取本地 config.yaml 并构造运行时配置。
// 现已接入真实 YAML 展开与 LLM provider；模型角色桶与上下文提供者从展开结果生成。
func loadTntConfigFromYaml(ctx context.Context, options YamlLoadOptions) (ConfigResult, error) {
	configPath := options.PackageIdentifier.FileURI
	if configPath == "" {
		configPath = coreconfig.ConfigYamlPath()
	}
	if options.PackageIdentifier.Content == nil {
		if _, err := os.Stat(configPath); err != nil {
			return ConfigResult{Errors: []coreconfig.ConfigValidationError{{Fatal: true, Message: fmt.Sprintf("config file not found: %s", configPath)}}, ConfigLoadInterrupted: true}, nil
		}
	}
	loaded, err := coreconfig.LoadConfiguration(ctx, &configPath, nil, nil, nil)
	if err != nil {
		return ConfigResult{}, err
	}
	contextBlocks := readContextBlocks(configPath)
	runtimeConfig, errs := buildRuntimeConfig(ctx, loaded.Config, contextBlocks, options)
	return ConfigResult{
		Config:                runtimeConfig,
		Errors:                errs,
		ConfigLoadInterrupted: false,
		ConfigName:            loaded.Config.Name,
	}, nil
}

func readContextBlocks(configPath string) []coreconfig.ConfigContextProvider {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil
	}
	raw := struct {
		Context []map[string]any `yaml:"context"`
	}{}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil
	}
	blocks := make([]coreconfig.ConfigContextProvider, 0, len(raw.Context))
	for _, entry := range raw.Context {
		provider, _ := entry["provider"].(string)
		if provider == "" {
			continue
		}
		block := coreconfig.ConfigContextProvider{Provider: provider}
		if name, ok := entry["name"].(string); ok {
			block.Name = name
		}
		if params, ok := entry["params"].(map[string]any); ok {
			block.Params = params
		}
		blocks = append(blocks, block)
	}
	return blocks
}

func buildRuntimeConfig(ctx context.Context, unrolled coreconfig.AssistantUnrolled, contextBlocks []coreconfig.ConfigContextProvider, options YamlLoadOptions) (*core.TntConfig, []coreconfig.ConfigValidationError) {
	errs := []coreconfig.ConfigValidationError{}
	providers, providerErrs, _ := coreconfig.LoadConfigContextProviders(contextBlocks, false, string(options.IDEInfo.IdeType))
	errs = append(errs, providerErrs...)
	cfg := &core.TntConfig{
		ModelsByRole:        map[core.ModelRole][]core.ILLM{},
		SelectedModelByRole: map[core.ModelRole]core.ILLM{},
		ContextProviders:    providers,
		SlashCommands:       []core.SlashCommandWithSource{},
		Tools:               []core.Tool{},
		MCPServerStatuses:   []core.MCPServerStatus{},
		Rules:               []core.RuleWithSource{},
	}
	for _, model := range unrolled.Models {
		llm, err := modelToLLM(ctx, model, options)
		if err != nil {
			errs = append(errs, coreconfig.ConfigValidationError{Message: err.Error(), Fatal: false})
			continue
		}
		if llm == nil {
			continue
		}
		roles := model.Roles
		if len(roles) == 0 {
			roles = []string{"chat"}
		}
		for _, role := range roles {
			key := core.ModelRole(role)
			cfg.ModelsByRole[key] = append(cfg.ModelsByRole[key], llm)
			if _, selected := cfg.SelectedModelByRole[key]; !selected {
				cfg.SelectedModelByRole[key] = llm
			}
		}
	}
	return cfg, errs
}

func modelToLLM(ctx context.Context, model coreconfig.ModelConfig, options YamlLoadOptions) (core.ILLM, error) {
	if model.Provider == "transformers.js" {
		return llms.NewTransformersJsEmbeddingsProvider(core.LLMOptions{Title: model.Name}), nil
	}
	desc := core.ModelDescription{
		Title:          model.Name,
		Provider:       model.Provider,
		Model:          model.Model,
		APIKey:         model.APIKey,
		APIBase:        model.APIBase,
		RequestOptions: model.RequestOptions,
	}
	if model.ContextLength != nil {
		desc.ContextLength = *model.ContextLength
	}
	if model.DefaultCompletionOptions != nil && model.DefaultCompletionOptions.MaxTokens != nil {
		desc.CompletionOptions = &core.BaseCompletionOptions{MaxTokens: model.DefaultCompletionOptions.MaxTokens}
	}
	for _, role := range model.Roles {
		desc.Roles = append(desc.Roles, core.ModelRole(role))
	}
	instance := llms.LLMFromDescription(
		desc,
		func(path string) (string, error) {
			data, err := os.ReadFile(path)
			return string(data), err
		},
		func(path string) (string, bool) { return path, true },
		options.UniqueID,
		core.IdeSettings{},
		options.LLMLogger,
		nil,
	)
	if llm, ok := instance.(core.ILLM); ok && llm != nil {
		return llm, nil
	}
	return nil, fmt.Errorf("unknown LLM provider %q", model.Provider)
}

// configProfileLoaderAdapter 把 profile 包的加载器适配成 config 包的窄接口。
type configProfileLoaderAdapter struct {
	loader *LocalProfileLoader
}

func (a *configProfileLoaderAdapter) Description() coreconfig.ProfileDescription {
	d := a.loader.GetDescription()
	if d == nil {
		return coreconfig.ProfileDescription{}
	}
	return coreconfig.ProfileDescription{
		FullSlug: coreconfig.FullSlug{
			OwnerSlug:   d.FullSlug.OwnerSlug,
			PackageSlug: d.FullSlug.PackageSlug,
			VersionSlug: d.FullSlug.VersionSlug,
		},
		Title:   d.Title,
		ID:      d.ID,
		IconURL: d.IconURL,
		Errors:  d.Errors,
		URI:     d.URI,
	}
}

func (a *configProfileLoaderAdapter) DoLoadConfig(ctx context.Context) (coreconfig.ConfigResult[core.TntConfig], error) {
	result, err := a.loader.DoLoadConfig(ctx)
	if err != nil {
		return coreconfig.ConfigResult[core.TntConfig]{}, err
	}
	return coreconfig.ConfigResult[core.TntConfig]{
		Config:                result.Config,
		Errors:                result.Errors,
		ConfigLoadInterrupted: result.ConfigLoadInterrupted,
		ConfigName:            result.ConfigName,
	}, nil
}

func (a *configProfileLoaderAdapter) SetIsActive(isActive bool) { a.loader.SetIsActive(isActive) }

func init() {
	coreconfig.NewLocalProfileLoaderHook = func(ide core.IDE, llmLogger core.ILLMLogger, override *coreconfig.DefinitionFile) coreconfig.IProfileLoader {
		var overrideFile *OverrideAssistantFile
		if override != nil {
			overrideFile = &OverrideAssistantFile{Path: override.Path, Content: override.Content}
		}
		return &configProfileLoaderAdapter{loader: NewLocalProfileLoader(ide, llmLogger, overrideFile)}
	}
}

func llmTitle(model core.ILLM) string {
	if titled, ok := model.(interface{ ConfigTitle() string }); ok {
		if title := titled.ConfigTitle(); title != "" {
			return title
		}
	}
	return llmModelName(model)
}

func llmModelName(model core.ILLM) string {
	if named, ok := model.(interface{ ConfigModel() string }); ok {
		return named.ConfigModel()
	}
	return ""
}

func llmProviderName(model core.ILLM) string {
	if provider, ok := model.(interface{ ConfigProviderName() string }); ok {
		return provider.ConfigProviderName()
	}
	return ""
}
