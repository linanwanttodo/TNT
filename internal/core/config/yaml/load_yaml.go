// config.yaml 加载与展开：本地 .tnt 块注入、assistant 展开、模型/命令/规则/提供者装配。
//
// 展开、validation、MCP、slash command、context provider 等跨批次模块尚未全部落盘，
// 这里保持 TS 的装配顺序与语义，对缺失模块提供可替换钩子（默认空操作）。
//
// 来源：core/config/yaml/loadYaml.ts
package yaml

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ConfigValidationError 与配置校验错误同形。
type ConfigValidationError = coreconfig.ConfigValidationError

// PackageIdentifier 标识配置包来源。
type PackageIdentifier struct {
	URIType string  `json:"uriType"`
	FileURI string  `json:"fileUri"`
	Content *string `json:"content,omitempty"`
}

// RegistryClient 是 config-yaml 的 registry 客户端（仅需 rootPath）。
type RegistryClient struct {
	RootPath string
}

// AssistantUnrolled 是展开后的 assistant 配置。
type AssistantUnrolled struct {
	Name           string               `json:"name"`
	Version        string               `json:"version,omitempty"`
	Schema         string               `json:"schema,omitempty"`
	Models         []ModelConfig        `json:"models,omitempty"`
	Rules          []any                `json:"rules,omitempty"`
	Context        []map[string]any     `json:"context,omitempty"`
	Data           []map[string]any     `json:"data,omitempty"`
	Docs           []map[string]any     `json:"docs,omitempty"`
	McpServers     []MCPServer          `json:"mcpServers,omitempty"`
	Prompts        []map[string]any     `json:"prompts,omitempty"`
	RequestOptions *core.RequestOptions `json:"requestOptions,omitempty"`
	SourceFile     string               `json:"sourceFile,omitempty"`
}

// ConfigResult 是 YAML 加载结果。
type ConfigResult struct {
	Config                *AssistantUnrolled
	Errors                []ConfigValidationError
	ConfigLoadInterrupted bool
	ConfigName            string
}

// TntRuntimeConfig 是 YAML 转换后的运行时配置（角色桶持有 YAML 模型对象）。
type TntRuntimeConfig struct {
	*core.TntConfig
	ModelsByRole        map[string][]*BaseLLM
	SelectedModelByRole map[string]*BaseLLM
}

// 跨批次钩子。
var (
	GetAllDotTntDefinitionFilesFn = func(ctx context.Context, ide core.IDE, options map[string]any, blockType BlockTypeName) []LocalBlockFile {
		return nil
	}
	UnrollAssistantFn = func(ctx context.Context, identifier PackageIdentifier, registry *RegistryClient, options UnrollOptions) (ConfigResult, error) {
		return ConfigResult{}, nil
	}
	MergeUnrolledAssistantsFn = func(base, overlay *AssistantUnrolled) *AssistantUnrolled {
		if base == nil {
			return overlay
		}
		if overlay == nil {
			return base
		}
		merged := *base
		merged.Models = append(append([]ModelConfig(nil), base.Models...), overlay.Models...)
		merged.Rules = append(append([]any(nil), base.Rules...), overlay.Rules...)
		merged.Context = append(append([]map[string]any(nil), base.Context...), overlay.Context...)
		merged.Data = append(append([]map[string]any(nil), base.Data...), overlay.Data...)
		merged.Docs = append(append([]map[string]any(nil), base.Docs...), overlay.Docs...)
		merged.McpServers = append(append([]MCPServer(nil), base.McpServers...), overlay.McpServers...)
		merged.Prompts = append(append([]map[string]any(nil), base.Prompts...), overlay.Prompts...)
		return &merged
	}
	PromptFilesFn = func(ctx context.Context, ide core.IDE, promptPath *string, includeGlobal bool) ([]PromptFile, error) {
		return nil, nil
	}
	SlashCommandFromPromptFileFn = func(path, content string) *core.SlashCommandWithSource {
		return nil
	}
	LegacyBuiltInSlashCommandsFn = func() []core.SlashCommandWithSource { return nil }
	ConvertPromptBlockFn         = func(prompt map[string]any) (*core.SlashCommandWithSource, error) {
		return nil, errors.New("prompt block conversion unavailable")
	}
	PluginContributionsFn         = func() *PluginContributions { return &PluginContributions{} }
	PluginCommandToSlashCommandFn = func(command PluginCommand) core.SlashCommandWithSource {
		return core.SlashCommandWithSource{}
	}
	LoadConfigContextProvidersFn = func(ctx context.Context, contextBlocks []map[string]any, hasDocs bool, ideType string) ([]core.IContextProvider, []ConfigValidationError, error) {
		return nil, nil, nil
	}
	LoadJsonMcpConfigsFn = func(ctx context.Context, ide core.IDE, includeGlobal bool, requestOptions *core.RequestOptions) ([]InternalMcpOptions, []ConfigValidationError, error) {
		return nil, nil, nil
	}
	MCPManagerSetConnectionsFn       = func(options []InternalMcpOptions, ide core.IDE) {}
	TransformersEmbeddingsProviderFn = func(title string) *BaseLLM {
		return &BaseLLM{ProviderName: "transformers.js", Title: title}
	}
)

// BlockTypeName 是 block 类型。
type BlockTypeName string

const (
	BlockTypeModels     BlockTypeName = "models"
	BlockTypeContext    BlockTypeName = "context"
	BlockTypeData       BlockTypeName = "data"
	BlockTypeMcpServers BlockTypeName = "mcpServers"
	BlockTypeRules      BlockTypeName = "rules"
	BlockTypePrompts    BlockTypeName = "prompts"
	BlockTypeDocs       BlockTypeName = "docs"
)

// BlockTypes 是全部 block 类型（与 config-yaml BLOCK_TYPES 顺序一致）。
var BlockTypes = []BlockTypeName{
	BlockTypeModels, BlockTypeContext, BlockTypeData, BlockTypeMcpServers,
	BlockTypeRules, BlockTypePrompts, BlockTypeDocs,
}

// LocalBlockFile 是本地 .tnt 定义文件。
type LocalBlockFile struct {
	Path    string
	Content string
}

// PromptFile 是提示词文件。
type PromptFile struct {
	Path    string
	Content string
}

// PluginCommand 是插件贡献的命令。
type PluginCommand struct {
	Name        string
	Description string
}

// PluginContributions 是插件贡献集合。
type PluginContributions struct {
	Commands   []PluginCommand
	McpServers map[string]map[string]any
}

type loadConfigYamlOptions struct {
	OverrideConfigYaml *AssistantUnrolled
	IDESettings        core.IdeSettings
	IDE                core.IDE
	PackageIdentifier  PackageIdentifier
}

func loadConfigYaml(ctx context.Context, options loadConfigYamlOptions) ConfigResult {
	var localPackageIdentifiers []PackageIdentifier
	for _, blockType := range BlockTypes {
		blocks := GetAllDotTntDefinitionFilesFn(ctx, options.IDE, map[string]any{
			"includeGlobal":    true,
			"includeWorkspace": true,
			"fileExtType":      "yaml",
		}, blockType)
		for _, block := range blocks {
			content := block.Content
			localPackageIdentifiers = append(localPackageIdentifiers, PackageIdentifier{
				URIType: "file",
				FileURI: block.Path,
				Content: &content,
			})
		}
	}

	getRegistryClient := func() *RegistryClient {
		var rootPath string
		if options.PackageIdentifier.URIType == "file" {
			rootPath = filepath.Dir(strings.TrimPrefix(options.PackageIdentifier.FileURI, "file://"))
		}
		return &RegistryClient{RootPath: rootPath}
	}

	var errorsList []ConfigValidationError
	var config *AssistantUnrolled

	if options.OverrideConfigYaml != nil {
		config = options.OverrideConfigYaml
		if len(localPackageIdentifiers) > 0 {
			unrolledLocal := UnrollLocalYamlBlocks(ctx, localPackageIdentifiers, options.IDE, getRegistryClient())
			errorsList = append(errorsList, unrolledLocal.Errors...)
			if unrolledLocal.Config != nil {
				config = MergeUnrolledAssistantsFn(config, unrolledLocal.Config)
			}
		}
	} else {
		unrollResult, err := UnrollAssistantFn(ctx, options.PackageIdentifier, getRegistryClient(), UnrollOptions{
			RenderSecrets:   true,
			CurrentUserSlug: "",
			PlatformClient:  NewLocalPlatformClient(options.IDE),
			InjectBlocks:    localPackageIdentifiers,
		})
		if err != nil {
			errorsList = append(errorsList, ConfigValidationError{Message: err.Error(), Fatal: true})
		} else {
			config = unrollResult.Config
			errorsList = append(errorsList, unrollResult.Errors...)
		}
	}

	if config != nil {
		errorsList = append(errorsList, ValidateConfigYaml(*config)...)
	}

	for _, err := range errorsList {
		if err.Fatal {
			return ConfigResult{Errors: errorsList, Config: nil, ConfigLoadInterrupted: true}
		}
	}
	return ConfigResult{Config: config, Errors: errorsList, ConfigLoadInterrupted: false}
}

// ValidateConfigYaml 校验展开后的 assistant 配置（config-yaml validation 的最小实现）。
func ValidateConfigYaml(config AssistantUnrolled) []ConfigValidationError {
	var errorsList []ConfigValidationError
	if config.Name == "" {
		errorsList = append(errorsList, ConfigValidationError{Fatal: true, Message: "name is required"})
	}
	for i, server := range config.McpServers {
		if server.Name == "" {
			errorsList = append(errorsList, ConfigValidationError{Fatal: true, Message: fmt.Sprintf("mcpServers.%d.name is required", i)})
		}
		if server.Command == "" && server.URL == "" {
			errorsList = append(errorsList, ConfigValidationError{Fatal: true, Message: fmt.Sprintf("mcpServers.%d requires command or url", i)})
		}
	}
	return errorsList
}

// ConfigYamlToTntConfig 把展开后的 assistant 配置转换为运行时配置。
func ConfigYamlToTntConfig(ctx context.Context, unrolledAssistant AssistantUnrolled, ide core.IDE, ideInfo core.IdeInfo, uniqueID string, llmLogger core.ILLMLogger) (*TntRuntimeConfig, []ConfigValidationError, error) {
	localErrors := []ConfigValidationError{}

	continueConfig := &core.TntConfig{
		SlashCommands:       []core.SlashCommandWithSource{},
		Tools:               []core.Tool{},
		MCPServerStatuses:   []core.MCPServerStatus{},
		ContextProviders:    []core.IContextProvider{},
		Rules:               []core.RuleWithSource{},
		Experimental:        &core.ExperimentalConfig{},
		SelectedModelByRole: map[string]core.ILLM{},
		ModelsByRole:        map[string][]core.ILLM{},
	}
	if unrolledAssistant.RequestOptions != nil {
		options := *unrolledAssistant.RequestOptions
		continueConfig.RequestOptions = &options
	}
	runtimeConfig := &TntRuntimeConfig{
		TntConfig:           continueConfig,
		ModelsByRole:        map[string][]*BaseLLM{},
		SelectedModelByRole: map[string]*BaseLLM{},
	}

	for _, rawRule := range unrolledAssistant.Rules {
		if rawRule == nil {
			continue
		}
		continueConfig.Rules = append(continueConfig.Rules, ConvertYamlRuleToTntRule(rawRule))
	}

	for _, entry := range unrolledAssistant.Data {
		continueConfig.Data = append(continueConfig.Data, entry)
	}
	for _, doc := range unrolledAssistant.Docs {
		title, _ := doc["name"].(string)
		startURL, _ := doc["startUrl"].(string)
		rootURL, _ := doc["rootUrl"].(string)
		faviconURL, _ := doc["faviconUrl"].(string)
		sourceFile, _ := doc["sourceFile"].(string)
		continueConfig.Docs = append(continueConfig.Docs, core.SiteIndexingConfig{
			Title:      title,
			StartURL:   startURL,
			FaviconURL: faviconURL,
		})
		_ = rootURL
		_ = sourceFile
	}

	// 提示词文件
	promptFiles, err := PromptFilesFn(ctx, ide, nil, true)
	if err != nil {
		localErrors = append(localErrors, ConfigValidationError{
			Fatal:   false,
			Message: fmt.Sprintf("Error loading local prompt files: %s", err.Error()),
		})
	} else {
		for _, file := range promptFiles {
			func() {
				defer func() {
					if r := recover(); r != nil {
						localErrors = append(localErrors, ConfigValidationError{
							Fatal:   false,
							Message: fmt.Sprintf("Failed to convert prompt file %s to slash command: %v", file.Path, r),
						})
					}
				}()
				if slashCommand := SlashCommandFromPromptFileFn(file.Path, file.Content); slashCommand != nil {
					continueConfig.SlashCommands = append(continueConfig.SlashCommands, *slashCommand)
				}
			}()
		}
	}

	// 内置旧版命令始终可用
	for _, command := range LegacyBuiltInSlashCommandsFn() {
		exists := false
		for _, existing := range continueConfig.SlashCommands {
			if existing.Name == command.Name {
				exists = true
				break
			}
		}
		if !exists {
			if command.Source == "" {
				command.Source = "built-in-legacy"
			}
			continueConfig.SlashCommands = append(continueConfig.SlashCommands, command)
		}
	}

	for _, prompt := range unrolledAssistant.Prompts {
		slashCommand, err := ConvertPromptBlockFn(prompt)
		if err != nil {
			name, _ := prompt["name"].(string)
			localErrors = append(localErrors, ConfigValidationError{
				Message: fmt.Sprintf("Error loading prompt %s: %s", name, err.Error()),
				Fatal:   false,
			})
			continue
		}
		if slashCommand != nil {
			continueConfig.SlashCommands = append(continueConfig.SlashCommands, *slashCommand)
		}
	}

	pluginContributions := PluginContributionsFn()
	for _, pluginCommand := range pluginContributions.Commands {
		exists := false
		for _, command := range continueConfig.SlashCommands {
			if command.Name == pluginCommand.Name {
				exists = true
				break
			}
		}
		if !exists {
			continueConfig.SlashCommands = append(continueConfig.SlashCommands, PluginCommandToSlashCommandFn(pluginCommand))
		}
	}

	defaultModelRoles := []string{"chat", "summarize", "apply", "edit", "commitMessage"}
	for _, model := range unrolledAssistant.Models {
		roles := model.Roles
		if roles == nil {
			roles = defaultModelRoles
		}
		model.Roles = roles
		llms := LLMsFromModelConfig(ctx, model, uniqueID, llmLogger, runtimeConfig)
		if len(llms) == 0 && findLLMClass(model.Provider) != nil {
			// 无返回通常表示 provider 未注册，不视为错误。
		}
		if len(llms) == 0 {
			continue
		}
		if hasRole(roles, "chat") {
			runtimeConfig.ModelsByRole["chat"] = append(runtimeConfig.ModelsByRole["chat"], llms...)
		}
		if hasRole(roles, "summarize") {
			runtimeConfig.ModelsByRole["summarize"] = append(runtimeConfig.ModelsByRole["summarize"], llms...)
		}
		if hasRole(roles, "title") {
			runtimeConfig.ModelsByRole["title"] = append(runtimeConfig.ModelsByRole["title"], llms...)
		}
		if hasRole(roles, "classify") {
			runtimeConfig.ModelsByRole["classify"] = append(runtimeConfig.ModelsByRole["classify"], llms...)
		}
		if hasRole(roles, "apply") {
			runtimeConfig.ModelsByRole["apply"] = append(runtimeConfig.ModelsByRole["apply"], llms...)
		}
		if hasRole(roles, "edit") {
			runtimeConfig.ModelsByRole["edit"] = append(runtimeConfig.ModelsByRole["edit"], llms...)
		}
		if hasRole(roles, "autocomplete") {
			runtimeConfig.ModelsByRole["autocomplete"] = append(runtimeConfig.ModelsByRole["autocomplete"], llms...)
		}
		if hasRole(roles, "embed") {
			if model.Provider == "transformers.js" {
				provider := TransformersEmbeddingsProviderFn(model.Name)
				runtimeConfig.ModelsByRole["embed"] = append(runtimeConfig.ModelsByRole["embed"], provider)
			} else {
				runtimeConfig.ModelsByRole["embed"] = append(runtimeConfig.ModelsByRole["embed"], llms...)
			}
		}
		for _, role := range []string{"rerank", "subagent", "search", "advisor", "commitMessage"} {
			if hasRole(roles, role) {
				runtimeConfig.ModelsByRole[role] = append(runtimeConfig.ModelsByRole[role], llms...)
			}
		}
	}

	// VS Code 默认加入 transformers.js embed 模型
	if ideInfo.IdeType == "vscode" {
		hasTransformers := false
		for _, m := range runtimeConfig.ModelsByRole["embed"] {
			if m.ProviderName == "transformers.js" {
				hasTransformers = true
				break
			}
		}
		if !hasTransformers {
			runtimeConfig.ModelsByRole["embed"] = append(runtimeConfig.ModelsByRole["embed"], TransformersEmbeddingsProviderFn(""))
		}
	}

	providers, contextErrors, err := LoadConfigContextProvidersFn(ctx, unrolledAssistant.Context, len(unrolledAssistant.Docs) > 0, ideInfo.IdeType)
	if err != nil {
		return nil, localErrors, err
	}
	continueConfig.ContextProviders = providers
	localErrors = append(localErrors, contextErrors...)

	// MCP server 选项
	optionsList := make([]InternalMcpOptions, 0, len(unrolledAssistant.McpServers))
	for _, server := range unrolledAssistant.McpServers {
		optionsList = append(optionsList, ConvertYamlMcpConfigToInternalMcpOptions(server, unrolledAssistant.RequestOptions))
	}
	jsonServers, jsonErrors, err := LoadJsonMcpConfigsFn(ctx, ide, true, unrolledAssistant.RequestOptions)
	if err != nil {
		return nil, localErrors, err
	}
	localErrors = append(localErrors, jsonErrors...)
	optionsList = append(optionsList, jsonServers...)

	for name, mcpJSON := range pluginContributions.McpServers {
		exists := false
		for _, server := range optionsList {
			if server.Name == name {
				exists = true
				break
			}
		}
		if exists {
			continue
		}
		optionsList = append(optionsList, convertJSONMcpConfig(name, mcpJSON, unrolledAssistant.RequestOptions))
	}
	MCPManagerSetConnectionsFn(optionsList, ide)

	return runtimeConfig, localErrors, nil
}

func convertJSONMcpConfig(name string, config map[string]any, globalRequestOptions *core.RequestOptions) InternalMcpOptions {
	server := MCPServer{Name: name, SourceFile: "plugin"}
	if command, ok := config["command"].(string); ok {
		server.Command = command
	}
	if args, ok := config["args"].([]any); ok {
		for _, arg := range args {
			if str, ok := arg.(string); ok {
				server.Args = append(server.Args, str)
			}
		}
	}
	if url, ok := config["url"].(string); ok {
		server.URL = url
	}
	if env, ok := config["env"].(map[string]any); ok {
		server.Env = map[string]string{}
		for key, value := range env {
			if str, ok := value.(string); ok {
				server.Env[key] = str
			}
		}
	}
	return ConvertYamlMcpConfigToInternalMcpOptions(server, globalRequestOptions)
}

func hasRole(roles []string, target string) bool {
	for _, role := range roles {
		if role == target {
			return true
		}
	}
	return false
}

// LoadTntConfigFromYaml 是配置层的 YAML 入口：加载 → 转换 → 应用共享配置。
func LoadTntConfigFromYaml(ctx context.Context, options struct {
	IDE                core.IDE
	IDESettings        core.IdeSettings
	IDEInfo            core.IdeInfo
	UniqueID           string
	LLMLogger          core.ILLMLogger
	OverrideConfigYaml *AssistantUnrolled
	PackageIdentifier  PackageIdentifier
}) (ConfigResult, error) {
	unrolled := loadConfigYaml(ctx, loadConfigYamlOptions{
		OverrideConfigYaml: options.OverrideConfigYaml,
		IDESettings:        options.IDESettings,
		IDE:                options.IDE,
		PackageIdentifier:  options.PackageIdentifier,
	})
	if unrolled.Config == nil || unrolled.ConfigLoadInterrupted {
		return ConfigResult{
			Errors:                unrolled.Errors,
			Config:                nil,
			ConfigLoadInterrupted: true,
			ConfigName:            unrolled.ConfigName,
		}, nil
	}

	runtimeConfig, localErrors, err := ConfigYamlToTntConfig(ctx, *unrolled.Config, options.IDE, options.IDEInfo, options.UniqueID, options.LLMLogger)
	if err != nil {
		return ConfigResult{}, err
	}
	shared := sharedConfigFromGlobalContext()
	withShared := coreconfig.ModifyAnyConfigWithSharedConfig(runtimeConfig.TntConfig, shared)
	if withShared.AllowAnonymousTelemetry == nil {
		v := true
		withShared.AllowAnonymousTelemetry = &v
	}
	runtimeConfig.TntConfig = withShared
	return ConfigResult{
		Config:                unrolled.Config,
		Errors:                append(append([]ConfigValidationError(nil), unrolled.Errors...), localErrors...),
		ConfigLoadInterrupted: false,
		ConfigName:            unrolled.ConfigName,
	}, nil
}

func sharedConfigFromGlobalContext() coreconfig.SharedConfigSchema {
	raw := (&util.GlobalContext{}).GetSharedConfig()
	source := map[string]any{}
	for k, v := range raw {
		source[k] = v
	}
	return coreconfig.SharedConfigFromMap(source)
}

// 保留一个显式转换以表明 loadYaml 的入口与 doLoadConfig 的结果映射关系。
var _ = (func() *TntRuntimeConfig { return nil })
