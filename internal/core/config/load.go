// 旧版配置（config.json / .tntrc.json / config.ts）到运行时 TntConfig 的加载流水线。
// 来源：core/config/load.ts
package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	configjson "github.com/linanwanttodo/TNT/internal/core/config/json"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ---------- 外部注册表钩子 ----------
// TS 通过动态 import 延迟加载模型/提供者/工具注册表；Go 侧对应尚未落盘的批次，
// 统一用可替换钩子占位（shortcut 注释），落盘后注入真实实现。

// PluginCommandContribution 是插件贡献的斜杠命令（core/plugins/pluginContributions.ts）。
type PluginCommandContribution struct {
	Name        string
	Description string
	Content     string
}

// PluginSkillContribution 是插件贡献的技能。
type PluginSkillContribution struct {
	Name             string
	Description      string
	Path             string
	Group            string
	GroupDescription string
}

// PluginContributions 是插件贡献集合。
type PluginContributions struct {
	Commands   []PluginCommandContribution
	Skills     []PluginSkillContribution
	MCPServers map[string]any
}

var (
	// getPluginContributionsHook 待 core/plugins/pluginContributions.ts（batch 16）落盘后注入。
	getPluginContributionsHook = func() *PluginContributions { return nil }
	// validateConfigHook 指向已落盘的 validation.go（可被测试替换）。
	validateConfigHook = func(config *core.SerializedTntConfig) []ConfigValidationError {
		return ValidateConfig(*config)
	}
	// llmFromDescriptionHook 待 batch 06 llm/llms 落盘后注入。
	llmFromDescriptionHook = func(ctx context.Context, desc core.JSONModelDescription, uniqueID string, ideSettings core.IdeSettings, llmLogger core.ILLMLogger, completionOptions *core.BaseCompletionOptions) (core.ILLM, error) {
		return nil, nil
	}
	// newCustomLLMHook 待 batch 06 CustomLLM 落盘后注入。
	newCustomLLMHook = func(ctx context.Context, desc core.JSONModelDescription, llmLogger core.ILLMLogger, isFromAutoDetect bool) (core.ILLM, error) {
		return nil, errors.New("custom LLM class is not available yet")
	}
	// llmClassByNameHook 按 providerName 查找 LLM 类（嵌入/重排等）。
	llmClassByNameHook = func(providerName string) func(options core.LLMOptions) core.ILLM { return nil }
	// newLLMRerankerHook 待 batch 06 LLMReranker 落盘后注入。
	newLLMRerankerHook = func(llm core.ILLM) core.ILLM { return llm }
	// mcpManagerSetConnectionsHook 待 batch 08 MCPManagerSingleton 落盘后注入。
	mcpManagerSetConnectionsHook = func(options []core.TransportOptions, waitForConnections bool) {}
	// loadJsonMcpConfigsHook 待 batch 08 loadJsonMcpConfigs 落盘后注入。
	loadJsonMcpConfigsHook = func(ctx context.Context, ide core.IDE, silent bool, requestOptions *core.RequestOptions) ([]ConfigValidationError, []core.TransportOptions) {
		return nil, nil
	}
	// newCustomContextProviderHook 待 batch 07 CustomContextProvider 落盘后注入。
	newCustomContextProviderHook = func(cp core.CustomContextProvider) core.IContextProvider {
		return &simpleContextProvider{title: cp.Title}
	}
	// getBaseToolDefinitionsHook 待 batch 10 tools 落盘后注入。
	getBaseToolDefinitionsHook = func() []core.Tool { return []core.Tool{} }
	// serializeToolHook 清理不能进 JSON 的策略回调；真实铺设在 tools 包 init 中统一注册。
	serializeToolHook = func(tool core.Tool) core.Tool {
		tool.EvaluateToolCallPolicy = nil
		return tool
	}
	// getAllPromptFilesHook 待 03.3 promptFiles 落盘后注入。
	getAllPromptFilesHook = func(ctx context.Context, ide core.IDE, promptPath string, checkV1 bool) ([]DefinitionFile, error) {
		return nil, nil
	}
	// slashCommandFromPromptFileHook 待 03.3 parsePromptFile 落盘后注入。
	slashCommandFromPromptFileHook = func(path, content string) *core.SlashCommandWithSource { return nil }
)

// 以下注册函数供各真实实现包在 init 中接入；传 nil 保持原默认实现。

func SetPluginContributionsProvider(fn func() *PluginContributions) {
	if fn != nil {
		getPluginContributionsHook = fn
	}
}

func SetLLMFromDescriptionResolver(fn func(ctx context.Context, desc core.JSONModelDescription, uniqueID string, ideSettings core.IdeSettings, llmLogger core.ILLMLogger, completionOptions *core.BaseCompletionOptions) (core.ILLM, error)) {
	if fn != nil {
		llmFromDescriptionHook = fn
	}
}

func SetLLMClassByNameResolver(fn func(providerName string) func(options core.LLMOptions) core.ILLM) {
	if fn != nil {
		llmClassByNameHook = fn
	}
}

func SetNewLLMRerankerFactory(fn func(llm core.ILLM) core.ILLM) {
	if fn != nil {
		newLLMRerankerHook = fn
	}
}

func SetMCPManagerSetConnectionsHook(fn func(options []core.TransportOptions, waitForConnections bool)) {
	if fn != nil {
		mcpManagerSetConnectionsHook = fn
	}
}

func SetLoadJsonMcpConfigsHook(fn func(ctx context.Context, ide core.IDE, silent bool, requestOptions *core.RequestOptions) ([]ConfigValidationError, []core.TransportOptions)) {
	if fn != nil {
		loadJsonMcpConfigsHook = fn
	}
}

func SetNewCustomContextProviderHook(fn func(cp core.CustomContextProvider) core.IContextProvider) {
	if fn != nil {
		newCustomContextProviderHook = fn
	}
}

func SetGetBaseToolDefinitionsHook(fn func() []core.Tool) {
	if fn != nil {
		getBaseToolDefinitionsHook = fn
	}
}

func SetSerializeToolHook(fn func(tool core.Tool) core.Tool) {
	if fn != nil {
		serializeToolHook = fn
	}
}

func SetGetAllPromptFilesHook(fn func(ctx context.Context, ide core.IDE, promptPath string, checkV1 bool) ([]DefinitionFile, error)) {
	if fn != nil {
		getAllPromptFilesHook = fn
	}
}

func SetSlashCommandFromPromptFileHook(fn func(path, content string) *core.SlashCommandWithSource) {
	if fn != nil {
		slashCommandFromPromptFileHook = fn
	}
}

// GetPluginContributions 返回宿主注册的插件贡献（尚未接线时返回 nil）。
func GetPluginContributions() *PluginContributions {
	if getPluginContributionsHook == nil {
		return nil
	}
	return getPluginContributionsHook()
}

// GetPluginSkillContributions 供 markdown 包读取插件贡献的技能。
func GetPluginSkillContributions() []PluginSkillContribution {
	contributions := GetPluginContributions()
	if contributions == nil {
		return nil
	}
	return contributions.Skills
}

// ---------- JSONC / 配置解析 ----------

// ResolveSerializedConfig 读取 config.json，替换 env 里的环境变量后解析为结构体。
func ResolveSerializedConfig(filepath string) (*core.SerializedTntConfig, error) {
	parsed, err := resolveSerializedConfigMap(filepath)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(parsed)
	if err != nil {
		return nil, err
	}
	var config core.SerializedTntConfig
	if err := json.Unmarshal(encoded, &config); err != nil {
		return nil, err
	}
	return &config, nil
}

// resolveSerializedConfigMap 解析 JSONC 并在 env 字段存在时替换同名环境变量。
func resolveSerializedConfigMap(filepath string) (map[string]any, error) {
	raw, err := os.ReadFile(filepath)
	if err != nil {
		return nil, err
	}
	content := string(raw)
	parsed, err := parseJSONCObject(content)
	if err != nil {
		return nil, err
	}
	if envList, ok := parsed["env"].([]any); ok {
		env := map[string]string{}
		for _, kv := range os.Environ() {
			if idx := strings.Index(kv, "="); idx > 0 {
				env[kv[:idx]] = kv[idx+1:]
			}
		}
		for key, value := range getTntDotEnv() {
			env[key] = value
		}
		for _, item := range envList {
			envVar, ok := item.(string)
			if !ok {
				continue
			}
			if value, exists := env[envVar]; exists {
				content = strings.ReplaceAll(content, `"`+envVar+`"`, `"`+value+`"`)
			}
		}
		return parseJSONCObject(content)
	}
	return parsed, nil
}

func parseJSONCObject(content string) (map[string]any, error) {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(stripJSONCComments(content)), &parsed); err != nil {
		return nil, err
	}
	if parsed == nil {
		parsed = map[string]any{}
	}
	return parsed, nil
}

// stripJSONCComments 去掉注释与尾随逗号（与 json 子包同规则）。
func stripJSONCComments(input string) string {
	var out strings.Builder
	out.Grow(len(input))
	inString := false
	escaped := false
	for i := 0; i < len(input); i++ {
		c := input[i]
		if inString {
			out.WriteByte(c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			out.WriteByte(c)
			continue
		}
		if c == '/' && i+1 < len(input) && input[i+1] == '/' {
			for i < len(input) && input[i] != '\n' {
				i++
			}
			if i < len(input) {
				out.WriteByte('\n')
			}
			continue
		}
		if c == '/' && i+1 < len(input) && input[i+1] == '*' {
			i += 2
			for i+1 < len(input) && !(input[i] == '*' && input[i+1] == '/') {
				i++
			}
			if i+1 < len(input) {
				i++
			} else {
				i = len(input)
			}
			continue
		}
		out.WriteByte(c)
	}
	cleaned := out.String()
	var result strings.Builder
	result.Grow(len(cleaned))
	inString = false
	escaped = false
	for i := 0; i < len(cleaned); i++ {
		c := cleaned[i]
		if inString {
			result.WriteByte(c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			result.WriteByte(c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(cleaned) && (cleaned[j] == ' ' || cleaned[j] == '\t' || cleaned[j] == '\n' || cleaned[j] == '\r') {
				j++
			}
			if j < len(cleaned) && (cleaned[j] == '}' || cleaned[j] == ']') {
				continue
			}
		}
		result.WriteByte(c)
	}
	return result.String()
}

// ---------- 合并规则 ----------

type mergeKeyFunc = func(a, b any) bool

var configMergeKeys = map[string]mergeKeyFunc{
	"models": func(a, b any) bool {
		return jsonStringField(a, "title") == jsonStringField(b, "title")
	},
	"contextProviders": func(a, b any) bool {
		aName, bName := jsonStringField(a, "name"), jsonStringField(b, "name")
		if aName != "http" || bName != "http" {
			return aName == bName
		}
		return aName == bName && paramsURL(a) == paramsURL(b)
	},
	"slashCommands":  func(a, b any) bool { return jsonStringField(a, "name") == jsonStringField(b, "name") },
	"customCommands": func(a, b any) bool { return jsonStringField(a, "name") == jsonStringField(b, "name") },
}

func jsonStringField(value any, key string) string {
	object, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	field, _ := object[key].(string)
	return field
}

func paramsURL(value any) string {
	object, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	params, ok := object["params"].(map[string]any)
	if !ok {
		return ""
	}
	urlValue, _ := params["url"].(string)
	return urlValue
}

// mergeJSONInline 复刻 core/util/merge.ts 的 mergeJson。
// shortcut: core/util/merge.ts（02.x）尚未落盘，先内联。
func mergeJSONInline(first, second map[string]any, mergeBehavior string, mergeKeys map[string]mergeKeyFunc) map[string]any {
	copied := deepCopyMap(first)
	for key, secondValue := range second {
		firstValue, exists := copied[key]
		if !exists || mergeBehavior == "overwrite" {
			copied[key] = secondValue
			continue
		}
		secondArray, secondIsArray := secondValue.([]any)
		firstArray, firstIsArray := firstValue.([]any)
		if secondIsArray && firstIsArray {
			if mergeKey, ok := mergeKeys[key]; ok {
				kept := make([]any, 0, len(firstArray)+len(secondArray))
				for _, item := range firstArray {
					matched := false
					for _, incoming := range secondArray {
						if mergeKey(item, incoming) {
							matched = true
							break
						}
					}
					if !matched {
						kept = append(kept, item)
					}
				}
				copied[key] = append(kept, secondArray...)
			} else {
				copied[key] = append(append([]any{}, firstArray...), secondArray...)
			}
			continue
		}
		secondObject, secondIsObject := secondValue.(map[string]any)
		firstObject, firstIsObject := firstValue.(map[string]any)
		if secondIsObject && firstIsObject {
			copied[key] = mergeJSONInline(firstObject, secondObject, mergeBehavior, nil)
			continue
		}
		copied[key] = secondValue
	}
	return copied
}

func deepCopyMap(source map[string]any) map[string]any {
	if source == nil {
		return nil
	}
	encoded, err := json.Marshal(source)
	if err != nil {
		return copyAnyMap(source)
	}
	var copied map[string]any
	if err := json.Unmarshal(encoded, &copied); err != nil {
		return copyAnyMap(source)
	}
	return copied
}

// ---------- 序列化配置加载 ----------

func loadSerializedConfig(
	ctx context.Context,
	workspaceConfigs []core.TntRcJson,
	ideSettings core.IdeSettings,
	ideType core.IdeType,
	overrideConfigJson *core.SerializedTntConfig,
	ide core.IDE,
) (ConfigResult[core.SerializedTntConfig], error) {
	var base configResultBase
	configMap := map[string]any{}
	if overrideConfigJson == nil {
		resolved, err := resolveSerializedConfigMap(getConfigJsonPath())
		if err != nil {
			return ConfigResult[core.SerializedTntConfig]{}, fmt.Errorf("Failed to parse config.json: %v", err)
		}
		configMap = resolved
	} else {
		encoded, err := json.Marshal(overrideConfigJson)
		if err != nil {
			return ConfigResult[core.SerializedTntConfig]{}, err
		}
		_ = json.Unmarshal(encoded, &configMap)
	}
	base.config = configMap

	var config core.SerializedTntConfig
	if encoded, err := json.Marshal(configMap); err == nil {
		_ = json.Unmarshal(encoded, &config)
	}
	errs := validateConfigHook(&config)
	for _, item := range errs {
		if item.Fatal {
			return ConfigResult[core.SerializedTntConfig]{
				Errors:                errs,
				Config:                nil,
				ConfigLoadInterrupted: true,
			}, nil
		}
	}

	// allowAnonymousTelemetry 缺省为 true
	configMap["allowAnonymousTelemetry"] = true

	for _, workspaceConfig := range workspaceConfigs {
		encoded, err := json.Marshal(workspaceConfig)
		if err != nil {
			continue
		}
		workspaceMap := map[string]any{}
		if err := json.Unmarshal(encoded, &workspaceMap); err != nil {
			continue
		}
		configMap = mergeJSONInline(configMap, workspaceMap, workspaceConfig.MergeBehavior, configMergeKeys)
	}

	if runtime.GOOS == "linux" && !isSupportedLanceDbCpuTargetForLinuxInline(ctx, ide) {
		configMap["disableIndexing"] = true
	}

	if encoded, err := json.Marshal(configMap); err == nil {
		config = core.SerializedTntConfig{}
		_ = json.Unmarshal(encoded, &config)
	}
	base.config = configMap
	return ConfigResult[core.SerializedTntConfig]{
		Config:                &config,
		Errors:                errs,
		ConfigLoadInterrupted: false,
	}, nil
}

// configResultBase 只是让编译器接受未使用的结构占位（保留 TS 的局部变量命名意图）。
type configResultBase struct {
	config map[string]any
}

// isSupportedLanceDbCpuTargetForLinuxInline 复刻 config/util.ts 的 CPU 特性检查，
// 并把结果缓存进 globalContext（文件级缓存语义一致）。
func isSupportedLanceDbCpuTargetForLinuxInline(ctx context.Context, ide core.IDE) bool {
	globalContext := &util.GlobalContext{}
	if cached, ok := globalContext.Get("isSupportedLanceDbCpuTargetForLinux"); ok {
		if value, isBool := cached.(bool); isBool {
			return value
		}
	}
	if runtime.GOARCH != "amd64" {
		_ = globalContext.Update("isSupportedLanceDbCpuTargetForLinux", true)
		return true
	}
	raw, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return true
	}
	flags := strings.ToLower(string(raw))
	supported := flags != "" && strings.Contains(flags, "avx2") && strings.Contains(flags, "fma")
	if !supported && ide != nil {
		go func() {
			_, _ = ide.ShowToast(ctx, core.ToastType("warning"), "Codebase indexing disabled - Your Linux system lacks required CPU features (AVX2, FMA)")
		}()
	}
	_ = globalContext.Update("isSupportedLanceDbCpuTargetForLinux", supported)
	return supported
}

// ---------- 中间配置 ----------

type intermediateConfig struct {
	serialized       core.SerializedTntConfig
	slashCommands    []core.SlashCommandWithSource
	contextProviders []any
}

func convertCustomCommandToSlashCommand(command core.CustomCommand) core.SlashCommandWithSource {
	commandName := strings.TrimPrefix(command.Name, "/")
	sourceFile := command.SourceFile
	return core.SlashCommandWithSource{
		SlashCommandDescription: core.SlashCommandDescription{
			Name:        commandName,
			Description: command.Description,
			Prompt:      command.Prompt,
		},
		Source:     "json-custom-command",
		SourceFile: sourceFile,
	}
}

// stripFrontmatter 去掉 markdown 头部 frontmatter。
func stripFrontmatter(content string) string {
	pattern := regexp.MustCompile(`(?s)^---\r?\n.*?\r?\n---\r?\n`)
	return strings.TrimLeft(pattern.ReplaceAllString(content, ""), " \t\r\n")
}

func pluginCommandToSlashCommand(command PluginCommandContribution) core.SlashCommandWithSource {
	return core.SlashCommandWithSource{
		SlashCommandDescription: core.SlashCommandDescription{
			Name:        command.Name,
			Description: command.Description,
			Prompt:      stripFrontmatter(command.Content),
		},
		Source: "plugin-command",
	}
}

func serializedToIntermediateConfig(ctx context.Context, initial core.SerializedTntConfig, ide core.IDE) intermediateConfig {
	slashCommands := []core.SlashCommandWithSource{}
	for _, command := range initial.CustomCommands {
		slashCommands = append(slashCommands, convertCustomCommandToSlashCommand(command))
	}

	// 兼容旧版 .prompts 目录里的斜杠命令
	promptPath := ""
	if initial.Experimental != nil {
		promptPath = initial.Experimental.PromptPath
	}
	if promptFiles, err := getAllPromptFilesHook(ctx, ide, promptPath, true); err == nil {
		for _, file := range promptFiles {
			if slashCommand := slashCommandFromPromptFileHook(file.Path, file.Content); slashCommand != nil {
				slashCommands = append(slashCommands, *slashCommand)
			}
		}
	}

	if contributions := GetPluginContributions(); contributions != nil {
		for _, command := range contributions.Commands {
			exists := false
			for _, existing := range slashCommands {
				if existing.Name == command.Name {
					exists = true
					break
				}
			}
			if !exists {
				slashCommands = append(slashCommands, pluginCommandToSlashCommand(command))
			}
		}
	}

	contextProviders := make([]any, 0, len(initial.ContextProviders))
	for _, provider := range initial.ContextProviders {
		contextProviders = append(contextProviders, provider)
	}

	return intermediateConfig{
		serialized:       initial,
		slashCommands:    slashCommands,
		contextProviders: contextProviders,
	}
}

// IsContextProviderWithParams 区分带参数的上下文提供者与自定义 JS 提供者。
func IsContextProviderWithParams(contextProvider any) bool {
	provider, ok := contextProvider.(core.ContextProviderWithParams)
	return ok && provider.Name != ""
}

// ---------- 运行时 LLM 元信息访问 ----------

// ConfiguredLLM 包装 core.ILLM 并携带配置层需要的元信息（TS BaseLLM 字段投影）。
// shortcut: 待 batch 06 llm 落盘后改为直接读取真实 LLM 字段。
type ConfiguredLLM struct {
	core.ILLM
	Title               string
	ModelName           string
	Provider            string
	Underlying          string
	Roles               []core.ModelRole
	RequestOptions      *core.RequestOptions
	SourceFile          string
	APIKey              string
	APIBase             string
	ContextLength       int
	AutoDetected        bool
	CompletionMaxTokens *int
}

func (c *ConfiguredLLM) ConfigTitle() string                        { return c.Title }
func (c *ConfiguredLLM) ConfigModel() string                        { return c.ModelName }
func (c *ConfiguredLLM) ConfigProviderName() string                 { return c.Provider }
func (c *ConfiguredLLM) ConfigRoles() []core.ModelRole              { return c.Roles }
func (c *ConfiguredLLM) ConfigRequestOptions() *core.RequestOptions { return c.RequestOptions }
func (c *ConfiguredLLM) SetConfigRequestOptions(options *core.RequestOptions) {
	c.RequestOptions = options
}
func (c *ConfiguredLLM) SetConfigRoles(roles []core.ModelRole) { c.Roles = roles }
func (c *ConfiguredLLM) ConfigSourceFile() string              { return c.SourceFile }
func (c *ConfiguredLLM) ConfigAPIKey() string                  { return c.APIKey }
func (c *ConfiguredLLM) ConfigAPIBase() string                 { return c.APIBase }
func (c *ConfiguredLLM) ConfigContextLength() int              { return c.ContextLength }

type llmConfigMeta interface {
	ConfigTitle() string
	ConfigModel() string
	ConfigProviderName() string
	ConfigRoles() []core.ModelRole
	ConfigRequestOptions() *core.RequestOptions
	SetConfigRequestOptions(*core.RequestOptions)
	SetConfigRoles([]core.ModelRole)
	ConfigSourceFile() string
	ConfigAPIKey() string
	ConfigAPIBase() string
	ConfigContextLength() int
}

func llmTitle(llm core.ILLM) string {
	if meta, ok := llm.(llmConfigMeta); ok {
		return meta.ConfigTitle()
	}
	return ""
}

func llmModel(llm core.ILLM) string {
	if meta, ok := llm.(llmConfigMeta); ok {
		return meta.ConfigModel()
	}
	return ""
}

func llmProviderName(llm core.ILLM) string {
	if meta, ok := llm.(llmConfigMeta); ok {
		return meta.ConfigProviderName()
	}
	if llm != nil {
		return llm.ProviderName()
	}
	return ""
}

func llmRoles(llm core.ILLM) []core.ModelRole {
	if meta, ok := llm.(llmConfigMeta); ok {
		return meta.ConfigRoles()
	}
	return nil
}

func llmRequestOptions(llm core.ILLM) *core.RequestOptions {
	if meta, ok := llm.(llmConfigMeta); ok {
		return meta.ConfigRequestOptions()
	}
	return nil
}

func setLLMRequestOptions(llm core.ILLM, options *core.RequestOptions) {
	if meta, ok := llm.(llmConfigMeta); ok {
		meta.SetConfigRequestOptions(options)
	}
}

func setLLMRoles(llm core.ILLM, roles []core.ModelRole) {
	if meta, ok := llm.(llmConfigMeta); ok {
		meta.SetConfigRoles(roles)
	}
}

func applyRequestOptionsToModels(models []core.ILLM, config *core.SerializedTntConfig, roles []core.ModelRole) {
	for _, model := range models {
		merged := &core.RequestOptions{}
		if config.RequestOptions != nil {
			*merged = *config.RequestOptions
		}
		if modelOptions := llmRequestOptions(model); modelOptions != nil {
			*merged = *modelOptions
			if config.RequestOptions != nil {
				base := *config.RequestOptions
				if base.Headers != nil || modelOptions.Headers != nil {
					headers := map[string]string{}
					for key, value := range base.Headers {
						headers[key] = value
					}
					for key, value := range modelOptions.Headers {
						headers[key] = value
					}
					base.Headers = headers
				}
				*merged = base
			}
		}
		setLLMRequestOptions(model, merged)
		if roles != nil && len(llmRoles(model)) == 0 {
			setLLMRoles(model, roles)
		}
	}
}

type intermediateToFinalOptions struct {
	config          intermediateConfig
	ide             core.IDE
	ideSettings     core.IdeSettings
	ideInfo         core.IdeInfo
	uniqueID        string
	llmLogger       core.ILLMLogger
	loadPromptFiles bool
}

// intermediateToFinalConfig 把中间配置解析成运行时 TntConfig（模型、提供者、角色桶等）。
func intermediateToFinalConfig(ctx context.Context, options intermediateToFinalOptions) (core.TntConfig, []ConfigValidationError, error) {
	config := &options.config.serialized
	errorsList := []ConfigValidationError{}
	models := []core.ILLM{}

	for _, desc := range config.Models {
		if desc.Title != "" {
			llm, err := llmFromDescriptionHook(ctx, desc, options.uniqueID, options.ideSettings, options.llmLogger, config.CompletionOptions)
			if err != nil || llm == nil {
				continue
			}
			if llmModel(llm) == "AUTODETECT" {
				modelNames, listErr := listModelsSafe(ctx, llm)
				if listErr != nil {
					fmt.Fprintln(os.Stderr, "Error listing models: ", listErr)
					continue
				}
				for _, modelName := range modelNames {
					detectedDesc := desc
					detectedDesc.Model = modelName
					detectedDesc.Title = modelName
					detectedDesc.IsFromAutoDetect = true
					detected, err := llmFromDescriptionHook(ctx, detectedDesc, options.uniqueID, options.ideSettings, options.llmLogger, config.CompletionOptions)
					if err == nil && detected != nil {
						models = append(models, detected)
					}
				}
			} else {
				models = append(models, llm)
			}
		} else {
			llm, err := newCustomLLMHook(ctx, desc, options.llmLogger, false)
			if err != nil || llm == nil {
				continue
			}
			if llmModel(llm) == "AUTODETECT" {
				modelNames, listErr := listModelsSafe(ctx, llm)
				if listErr != nil {
					fmt.Fprintln(os.Stderr, "Error listing models: ", listErr)
					continue
				}
				for _, modelName := range modelNames {
					detectedDesc := desc
					detectedDesc.Model = modelName
					detected, err := newCustomLLMHook(ctx, detectedDesc, options.llmLogger, true)
					if err == nil && detected != nil {
						models = append(models, detected)
					}
				}
			} else {
				models = append(models, llm)
			}
		}
	}

	applyRequestOptionsToModels(models, config, []core.ModelRole{"chat", "apply", "edit", "summarize"})

	tabAutocompleteModels := []core.ILLM{}
	for _, desc := range tabAutocompleteConfigs(config.TabAutocompleteModel) {
		if desc.Title != "" {
			llm, err := llmFromDescriptionHook(ctx, desc, options.uniqueID, options.ideSettings, options.llmLogger, config.CompletionOptions)
			if err == nil && llm != nil {
				tabAutocompleteModels = append(tabAutocompleteModels, llm)
			}
		} else {
			if llm, err := newCustomLLMHook(ctx, desc, options.llmLogger, false); err == nil && llm != nil {
				tabAutocompleteModels = append(tabAutocompleteModels, llm)
			}
		}
	}
	applyRequestOptionsToModels(tabAutocompleteModels, config, nil)

	contextProviderConfigs := []ConfigContextProvider{}
	for _, provider := range options.config.contextProviders {
		if IsContextProviderWithParams(provider) {
			typed := provider.(core.ContextProviderWithParams)
			contextProviderConfigs = append(contextProviderConfigs, ConfigContextProvider{
				Provider: typed.Name,
				Params:   typed.Params,
			})
		}
	}
	contextProviders, contextErrors, contextErr := LoadConfigContextProviders(contextProviderConfigs, len(config.Docs) > 0, options.ideInfo.IdeType)
	if contextErr != nil {
		return core.TntConfig{}, nil, contextErr
	}
	for _, provider := range options.config.contextProviders {
		if !IsContextProviderWithParams(provider) {
			if custom, ok := provider.(core.CustomContextProvider); ok {
				contextProviders = append(contextProviders, newCustomContextProviderHook(custom))
			}
		}
	}
	errorsList = append(errorsList, contextErrors...)

	newEmbedder := getEmbeddingsILLM(ctx, config.EmbeddingsProvider, options.ideInfo.IdeType, &errorsList)
	newReranker := getRerankingILLM(config, models, &errorsList)

	chatRole := core.ModelRole("chat")
	modelsByRole := map[core.ModelRole][]core.ILLM{
		"chat":          models,
		"edit":          models,
		"apply":         models,
		"summarize":     models,
		"title":         {},
		"classify":      {},
		"autocomplete":  append([]core.ILLM{}, tabAutocompleteModels...),
		"embed":         {},
		"rerank":        {},
		"subagent":      {},
		"search":        {},
		"advisor":       filterModelsByRole(models, "advisor"),
		"commitMessage": models,
	}
	if newEmbedder != nil {
		modelsByRole["embed"] = []core.ILLM{newEmbedder}
	}
	if newReranker != nil {
		modelsByRole["rerank"] = []core.ILLM{newReranker}
	}

	selectedModelByRole := map[core.ModelRole]core.ILLM{
		"chat": nil, "edit": nil, "apply": nil, "embed": newEmbedder,
		"autocomplete": nil, "rerank": newReranker, "summarize": nil,
		"title": nil, "classify": nil, "subagent": nil, "search": nil,
		"advisor": nil, "commitMessage": nil,
	}

	continueConfig := core.TntConfig{
		AllowAnonymousTelemetry: config.AllowAnonymousTelemetry,
		CompletionOptions:       config.CompletionOptions,
		RequestOptions:          config.RequestOptions,
		ContextProviders:        contextProviders,
		Tools:                   getBaseToolDefinitionsHook(),
		MCPServerStatuses:       []core.MCPServerStatus{},
		SlashCommands:           []core.SlashCommandWithSource{},
		ModelsByRole:            modelsByRole,
		SelectedModelByRole:     selectedModelByRole,
		DisableIndexing:         config.DisableIndexing,
		DisableSessionTitles:    config.DisableSessionTitles,
		UserToken:               config.UserToken,
		TabAutocompleteOptions:  config.TabAutocompleteOptions,
		UI:                      config.UI,
		Experimental:            config.Experimental,
		Analytics:               config.Analytics,
		Docs:                    config.Docs,
		Data:                    config.Data,
		Rules:                   []core.RuleWithSource{},
	}

	for _, cmd := range options.config.slashCommands {
		if cmd.Source == "" {
			cmd.Source = "config-ts-slash-command"
		}
		continueConfig.SlashCommands = append(continueConfig.SlashCommands, cmd)
	}

	if config.SystemMessage != "" {
		continueConfig.Rules = append([]core.RuleWithSource{{
			Rule: config.SystemMessage,
			RuleMetadata: core.RuleMetadata{
				Source: "json-systemMessage",
			},
		}}, continueConfig.Rules...)
	}

	// 触发 MCP 服务器刷新
	mcpOptions := []core.TransportOptions{}
	if config.Experimental != nil {
		for index, server := range config.Experimental.ModelContextProtocolServers {
			transport := server.Transport
			transport.ID = fmt.Sprintf("continue-mcp-server-%d", index+1)
			transport.Name = "MCP Server"
			transport.RequestOptions = mergeRequestOptionsInline(transport.RequestOptions, config.RequestOptions)
			mcpOptions = append(mcpOptions, transport)
		}
	}
	jsonMcpErrors, jsonMcpServers := loadJsonMcpConfigsHook(ctx, options.ide, true, config.RequestOptions)
	errorsList = append(errorsList, jsonMcpErrors...)
	mcpOptions = append(mcpOptions, jsonMcpServers...)

	if contributions := GetPluginContributions(); contributions != nil {
		for name, mcpJSON := range contributions.MCPServers {
			exists := false
			for _, server := range mcpOptions {
				if server.Name == name {
					exists = true
					break
				}
			}
			if exists {
				continue
			}
			mcpOptions = append(mcpOptions, convertPluginMcpToTransport(name, mcpJSON, config.RequestOptions))
		}
	}
	mcpManagerSetConnectionsHook(mcpOptions, false)

	// experimental.modelRoles 的 inlineEdit / applyCodeBlock 处理
	if config.Experimental != nil && config.Experimental.ModelRoles != nil {
		if inlineEditModel := config.Experimental.ModelRoles.InlineEdit; inlineEditModel != "" {
			if match := findModelByTitle(modelsByRole[chatRole], inlineEditModel); match != nil {
				continueConfig.SelectedModelByRole["edit"] = match
				continueConfig.ModelsByRole["edit"] = []core.ILLM{match}
			} else {
				errorsList = append(errorsList, ConfigValidationError{
					Fatal:   false,
					Message: fmt.Sprintf("experimental.modelRoles.inlineEdit model title %s not found in models array", inlineEditModel),
				})
			}
		}
		if applyBlockModel := config.Experimental.ModelRoles.ApplyCodeBlock; applyBlockModel != "" {
			if match := findModelByTitle(modelsByRole[chatRole], applyBlockModel); match != nil {
				continueConfig.SelectedModelByRole["apply"] = match
				continueConfig.ModelsByRole["apply"] = []core.ILLM{match}
			} else {
				errorsList = append(errorsList, ConfigValidationError{
					Fatal:   false,
					Message: fmt.Sprintf("experimental.modelRoles.applyCodeBlock model title %s not found in models array", applyBlockModel),
				})
			}
		}
	}

	if options.ideInfo.IdeType == "vscode" {
		hasTransformers := false
		for _, model := range continueConfig.ModelsByRole["embed"] {
			if llmProviderName(model) == "transformers.js" {
				hasTransformers = true
				break
			}
		}
		if !hasTransformers {
			if provider := transformersJsEmbeddingsProviderHook(""); provider != nil {
				continueConfig.ModelsByRole["embed"] = append(continueConfig.ModelsByRole["embed"], provider)
			}
		}
	}

	return continueConfig, errorsList, nil
}

func listModelsSafe(ctx context.Context, llm core.ILLM) ([]string, error) {
	if lister, ok := llm.(interface {
		ListModels(context.Context) ([]string, error)
	}); ok {
		return lister.ListModels(ctx)
	}
	return nil, nil
}

func tabAutocompleteConfigs(value any) []core.JSONModelDescription {
	if value == nil {
		return nil
	}
	if single, ok := value.(core.JSONModelDescription); ok {
		return []core.JSONModelDescription{single}
	}
	if list, ok := value.([]core.JSONModelDescription); ok {
		return list
	}
	return nil
}

func filterModelsByRole(models []core.ILLM, role core.ModelRole) []core.ILLM {
	filtered := []core.ILLM{}
	for _, model := range models {
		for _, candidate := range llmRoles(model) {
			if candidate == role {
				filtered = append(filtered, model)
				break
			}
		}
	}
	return filtered
}

func findModelByTitle(models []core.ILLM, title string) core.ILLM {
	for _, model := range models {
		if llmTitle(model) == title {
			return model
		}
	}
	return nil
}

func getEmbeddingsILLM(ctx context.Context, embedConfig *core.EmbeddingsProviderDescription, ideType core.IdeType, errorsList *[]ConfigValidationError) core.ILLM {
	if embedConfig != nil {
		provider := embedConfig.Provider
		if provider == "transformers.js" {
			return transformersJsEmbeddingsProviderHook("")
		}
		if cls := llmClassByNameHook(provider); cls != nil {
			modelName := embedConfig.Model
			if modelName == "" {
				modelName = "UNSPECIFIED"
			}
			return cls(core.LLMOptions{
				Model:      modelName,
				APIBase:    embedConfig.APIBase,
				APIKey:     embedConfig.APIKey,
				Deployment: embedConfig.Deployment,
				APIType:    embedConfig.APIType,
				APIVersion: embedConfig.APIVersion,
				ProjectID:  embedConfig.ProjectID,
				Profile:    embedConfig.Profile,
				Region:     embedConfig.Region,
			})
		}
		*errorsList = append(*errorsList, ConfigValidationError{
			Fatal:   false,
			Message: fmt.Sprintf("Embeddings provider %s not found", provider),
		})
		return nil
	}
	if ideType == "vscode" {
		return transformersJsEmbeddingsProviderHook("")
	}
	return nil
}

func getRerankingILLM(config *core.SerializedTntConfig, models []core.ILLM, errorsList *[]ConfigValidationError) core.ILLM {
	reranker := config.Reranker
	if reranker == nil {
		return nil
	}
	if reranker.Name == "llm" {
		modelTitle := ""
		if reranker.Params != nil {
			if value, ok := reranker.Params["modelTitle"].(string); ok {
				modelTitle = value
			}
		}
		var llm core.ILLM
		for _, model := range models {
			if llmTitle(model) == modelTitle {
				llm = model
				break
			}
		}
		if llm == nil {
			*errorsList = append(*errorsList, ConfigValidationError{
				Fatal:   false,
				Message: fmt.Sprintf("Unknown reranking model %s", modelTitle),
			})
			return nil
		}
		return newLLMRerankerHook(llm)
	}
	name := reranker.Name
	if cls := llmClassByNameHook(name); cls != nil {
		modelName := "UNSPECIFIED"
		options := core.LLMOptions{Model: modelName}
		if reranker.Params != nil {
			if value, ok := reranker.Params["model"].(string); ok {
				options.Model = value
			}
		}
		return cls(options)
	}
	*errorsList = append(*errorsList, ConfigValidationError{
		Fatal:   false,
		Message: fmt.Sprintf("Unknown reranking provider %s", name),
	})
	return nil
}

// mergeRequestOptionsInline 合并两层请求选项（后者覆盖前者，headers 合并）。
// shortcut: 待 batch 04 mergeConfigYamlRequestOptions 落盘后替换。
func mergeRequestOptionsInline(base, override *core.RequestOptions) *core.RequestOptions {
	if base == nil && override == nil {
		return nil
	}
	merged := &core.RequestOptions{}
	if base != nil {
		*merged = *base
	}
	if override != nil {
		baseHeaders := merged.Headers
		*merged = *override
		if baseHeaders != nil || override.Headers != nil {
			headers := map[string]string{}
			for key, value := range baseHeaders {
				headers[key] = value
			}
			for key, value := range override.Headers {
				headers[key] = value
			}
			merged.Headers = headers
		}
	}
	return merged
}

// convertPluginMcpToTransport 把插件贡献的 JSON MCP 配置转成内部传输选项。
// shortcut: 待 batch 08 convertJsonMcpConfigToYamlMcpConfig 落盘后替换。
func convertPluginMcpToTransport(name string, mcpJSON any, requestOptions *core.RequestOptions) core.TransportOptions {
	transport := core.TransportOptions{ID: name, Name: name, SourceFile: "plugin"}
	if object, ok := mcpJSON.(map[string]any); ok {
		if value, ok := object["type"].(string); ok {
			transport.Type = value
		}
		if value, ok := object["url"].(string); ok {
			transport.URL = value
		}
		if value, ok := object["command"].(string); ok {
			transport.Command = value
		}
		if value, ok := object["apiKey"].(string); ok {
			transport.APIKey = value
		}
		if args, ok := object["args"].([]any); ok {
			for _, arg := range args {
				if text, ok := arg.(string); ok {
					transport.Args = append(transport.Args, text)
				}
			}
		}
	}
	transport.RequestOptions = mergeRequestOptionsInline(transport.RequestOptions, requestOptions)
	return transport
}

// finalToBrowserConfig 生成发给前端的序列化配置（不含密钥与函数）。
func finalToBrowserConfig(ctx context.Context, final core.TntConfig, ide core.IDE) (core.BrowserSerializedTntConfig, error) {
	slashCommands := []core.SlashCommandDescWithSource{}
	for _, command := range final.SlashCommands {
		if command.Run != nil {
			continue
		}
		slashCommands = append(slashCommands, core.SlashCommandDescWithSource{
			SlashCommandDescription: command.SlashCommandDescription,
			Source:                  command.Source,
			SourceFile:              command.SourceFile,
			Slug:                    command.Slug,
		})
	}
	contextProviders := make([]core.ContextProviderDescription, 0, len(final.ContextProviders))
	for _, provider := range final.ContextProviders {
		contextProviders = append(contextProviders, provider.Description())
	}
	tools := make([]core.Tool, 0, len(final.Tools))
	for _, tool := range final.Tools {
		tools = append(tools, serializeToolHook(tool))
	}
	modelsByRole := map[core.ModelRole][]core.ModelDescription{}
	for _, role := range orderedModelRoles() {
		models, ok := final.ModelsByRole[role]
		if !ok {
			continue
		}
		serialized := make([]core.ModelDescription, 0, len(models))
		for _, model := range models {
			serialized = append(serialized, serializeModelDescription(model))
		}
		modelsByRole[role] = serialized
	}
	selectedModelByRole := map[core.ModelRole]*core.ModelDescription{}
	for role, model := range final.SelectedModelByRole {
		if model == nil {
			selectedModelByRole[role] = nil
			continue
		}
		serialized := serializeModelDescription(model)
		selectedModelByRole[role] = &serialized
	}
	return core.BrowserSerializedTntConfig{
		AllowAnonymousTelemetry: final.AllowAnonymousTelemetry,
		CompletionOptions:       final.CompletionOptions,
		RequestOptions:          final.RequestOptions,
		SlashCommands:           slashCommands,
		ContextProviders:        contextProviders,
		DisableIndexing:         final.DisableIndexing,
		DisableSessionTitles:    final.DisableSessionTitles,
		UserToken:               final.UserToken,
		UI:                      final.UI,
		Experimental:            final.Experimental,
		Analytics:               final.Analytics,
		Docs:                    final.Docs,
		Rules:                   final.Rules,
		Tools:                   tools,
		MCPServerStatuses:       final.MCPServerStatuses,
		TabAutocompleteOptions:  final.TabAutocompleteOptions,
		ModelsByRole:            modelsByRole,
		SelectedModelByRole:     selectedModelByRole,
		ModelCatalog:            serializeModelCatalog(final.ModelsByRole),
		ModelSources: &core.ModelSources{
			ConfigFile:   getPrimaryConfigFilePath(),
			SettingsFile: filepath.Join(getTntGlobalPath(), "settings.json"),
		},
	}, nil
}

// orderedModelRoles 固定模型角色顺序，避免 Go map 迭代顺序影响序列化结果。
func orderedModelRoles() []core.ModelRole {
	return []core.ModelRole{
		"chat", "edit", "apply", "summarize", "title", "classify",
		"autocomplete", "embed", "rerank", "subagent", "search", "advisor", "commitMessage",
	}
}

// serializeModelDescription 把配置层模型转成前端的序列化描述（不泄漏密钥）。
func serializeModelDescription(llm core.ILLM) core.ModelDescription {
	return LLMToSerializedModelDescription(toModelInstance(llm))
}

// serializeModelCatalog 返回去重后的模型目录（同一实例只出现一次）。
func serializeModelCatalog(modelsByRole map[core.ModelRole][]core.ILLM) []core.ModelDescription {
	seen := map[core.ILLM]bool{}
	catalog := []core.ModelDescription{}
	for _, role := range orderedModelRoles() {
		for _, model := range modelsByRole[role] {
			if model == nil || seen[model] {
				continue
			}
			seen[model] = true
			catalog = append(catalog, serializeModelDescription(model))
		}
	}
	return catalog
}

// toModelInstance 把 ILLM 投影成 03.2 modelCatalog 使用的 ModelInstance。
func toModelInstance(llm core.ILLM) *ModelInstance {
	instance := &ModelInstance{
		Model:          llmModel(llm),
		Title:          llmTitle(llm),
		ProviderName:   llmProviderName(llm),
		RequestOptions: llmRequestOptions(llm),
	}
	if meta, ok := llm.(llmConfigMeta); ok {
		instance.Roles = make([]string, 0, len(meta.ConfigRoles()))
		for _, role := range meta.ConfigRoles() {
			instance.Roles = append(instance.Roles, string(role))
		}
		instance.SourceFile = meta.ConfigSourceFile()
		instance.APIKey = meta.ConfigAPIKey()
		instance.APIBase = meta.ConfigAPIBase()
		instance.ContextLength = meta.ConfigContextLength()
	}
	if configured, ok := llm.(*ConfiguredLLM); ok {
		instance.UnderlyingProviderName = configured.Underlying
		instance.IsFromAutoDetect = configured.AutoDetected
	}
	return instance
}

// buildConfigTsandReadConfigJs 在 TS 里会编译并加载用户 config.ts。
// Go 版本不执行 JS/TS 配置文件（config.ts 已弃用），直接返回空内容。
// shortcut: 若必须支持 config.ts，需要引入 esbuild/JS 运行时；当前按已弃用处理。
func buildConfigTsandReadConfigJs(ctx context.Context, ide core.IDE, ideType core.IdeType) *string {
	return nil
}

// LoadTntConfigFromJson 加载旧版 config.json（叠加 .tntrc.json、sharedConfig）到运行时配置。
func LoadTntConfigFromJson(
	ctx context.Context,
	ide core.IDE,
	ideSettings core.IdeSettings,
	ideInfo core.IdeInfo,
	uniqueID string,
	llmLogger core.ILLMLogger,
	overrideConfigJson *core.SerializedTntConfig,
) (ConfigResult[core.TntConfig], error) {
	workspaceConfigs := configjson.GetWorkspaceRcConfigs(ctx, ide)
	serializedResult, err := loadSerializedConfig(ctx, workspaceConfigs, ideSettings, ideInfo.IdeType, overrideConfigJson, ide)
	if err != nil {
		return ConfigResult[core.TntConfig]{}, err
	}
	if serializedResult.Config == nil || serializedResult.ConfigLoadInterrupted {
		return ConfigResult[core.TntConfig]{
			Errors:                serializedResult.Errors,
			ConfigLoadInterrupted: true,
		}, nil
	}

	sharedConfig := (&util.GlobalContext{}).GetSharedConfig()
	withShared := applySharedConfigInline(*serializedResult.Config, sharedConfig)

	intermediate := serializedToIntermediateConfig(ctx, withShared, ide)

	// config.ts 已弃用：Go 版本不执行。
	_ = buildConfigTsandReadConfigJs(ctx, ide, ideInfo.IdeType)

	finalConfig, finalErrors, err := intermediateToFinalConfig(ctx, intermediateToFinalOptions{
		config:      intermediate,
		ide:         ide,
		ideSettings: ideSettings,
		ideInfo:     ideInfo,
		uniqueID:    uniqueID,
		llmLogger:   llmLogger,
	})
	if err != nil {
		return ConfigResult[core.TntConfig]{}, err
	}
	combinedErrors := append([]ConfigValidationError{}, serializedResult.Errors...)
	combinedErrors = append(combinedErrors, finalErrors...)
	return ConfigResult[core.TntConfig]{
		Config:                &finalConfig,
		Errors:                combinedErrors,
		ConfigLoadInterrupted: false,
	}, nil
}

// applySharedConfigInline 把共享配置（settings.json）中的字段覆盖到序列化配置上。
// shortcut: 待 03.2 sharedConfig.go 的 modifyAnyConfigWithSharedConfig 落盘后替换。
func applySharedConfigInline(config core.SerializedTntConfig, shared util.SharedConfigSchema) core.SerializedTntConfig {
	if shared == nil {
		return config
	}
	if value, ok := shared["useAutocompleteCache"].(bool); ok {
		if config.TabAutocompleteOptions == nil {
			config.TabAutocompleteOptions = &core.TabAutocompleteOptions{}
		}
		config.TabAutocompleteOptions.UseCache = value
	}
	if value, ok := shared["useAutocompleteMultilineCompletions"].(string); ok {
		if config.TabAutocompleteOptions == nil {
			config.TabAutocompleteOptions = &core.TabAutocompleteOptions{}
		}
		config.TabAutocompleteOptions.MultilineCompletions = value
	}
	if value, ok := shared["disableAutocompleteInFiles"].([]any); ok {
		if config.TabAutocompleteOptions == nil {
			config.TabAutocompleteOptions = &core.TabAutocompleteOptions{}
		}
		files := make([]string, 0, len(value))
		for _, item := range value {
			if text, ok := item.(string); ok {
				files = append(files, text)
			}
		}
		config.TabAutocompleteOptions.DisableInFiles = files
	}
	if value, ok := shared["modelTimeout"].(float64); ok {
		if config.TabAutocompleteOptions == nil {
			config.TabAutocompleteOptions = &core.TabAutocompleteOptions{}
		}
		config.TabAutocompleteOptions.ModelTimeout = int(value)
	}
	if value, ok := shared["debounceDelay"].(float64); ok {
		if config.TabAutocompleteOptions == nil {
			config.TabAutocompleteOptions = &core.TabAutocompleteOptions{}
		}
		config.TabAutocompleteOptions.DebounceDelay = int(value)
	}
	ensureUI := func() *core.TntUIConfig {
		if config.UI == nil {
			config.UI = &core.TntUIConfig{}
		}
		return config.UI
	}
	if value, ok := shared["codeBlockToolbarPosition"].(string); ok {
		ensureUI().CodeBlockToolbarPosition = value
	}
	if value, ok := shared["fontSize"].(float64); ok {
		ensureUI().FontSize = int(value)
	}
	if value, ok := shared["codeWrap"].(bool); ok {
		ensureUI().CodeWrap = value
	}
	if value, ok := shared["displayRawMarkdown"].(bool); ok {
		ensureUI().DisplayRawMarkdown = value
	}
	if value, ok := shared["showChatScrollbar"].(bool); ok {
		ensureUI().ShowChatScrollbar = value
	}
	if value, ok := shared["showSessionTabs"].(bool); ok {
		ensureUI().ShowSessionTabs = value
	}
	if value, ok := shared["continueAfterToolRejection"].(bool); ok {
		ensureUI().ContinueAfterToolRejection = value
	}
	if value, ok := shared["allowAnonymousTelemetry"].(bool); ok {
		config.AllowAnonymousTelemetry = &value
	}
	if value, ok := shared["disableIndexing"].(bool); ok {
		config.DisableIndexing = &value
	}
	if value, ok := shared["disableSessionTitles"].(bool); ok {
		config.DisableSessionTitles = &value
	}
	ensureExperimental := func() *core.ExperimentalConfig {
		if config.Experimental == nil {
			config.Experimental = &core.ExperimentalConfig{}
		}
		return config.Experimental
	}
	if value, ok := shared["enableExperimentalTools"].(bool); ok {
		ensureExperimental().EnableExperimentalTools = value
	}
	if value, ok := shared["codeMode"].(bool); ok {
		ensureExperimental().CodeMode = value
	}
	if value, ok := shared["promptPath"].(string); ok {
		ensureExperimental().PromptPath = value
	}
	if value, ok := shared["useChromiumForDocsCrawling"].(bool); ok {
		ensureExperimental().UseChromiumForDocsCrawling = value
	}
	if value, ok := shared["readResponseTTS"].(bool); ok {
		ensureExperimental().ReadResponseTTS = value
	}
	if value, ok := shared["useCurrentFileAsContext"].(bool); ok {
		ensureExperimental().UseCurrentFileAsContext = value
	}
	if value, ok := shared["onlyUseSystemMessageTools"].(bool); ok {
		ensureExperimental().OnlyUseSystemMessageTools = value
	}
	if value, ok := shared["codebaseToolCallingOnly"].(bool); ok {
		ensureExperimental().CodebaseToolCallingOnly = value
	}
	if value, ok := shared["enableStaticContextualization"].(bool); ok {
		ensureExperimental().EnableStaticContextualization = value
	}
	return config
}
