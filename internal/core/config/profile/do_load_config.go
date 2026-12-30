// 单次完整配置加载：选择 YAML/JSON 加载路径、合并 settings 模型、加载规则、
// 校正角色选中模型、合并 MCP 工具与配置依赖工具、去重检查与遥测开关。
//
// 该文件横跨 MCP manager、tools、slash commands、settings migration 等大量其它批次的模块。
// 为让本包当前可独立编译并保留调用顺序/分支语义，跨模块调用通过可替换的钩子函数暴露
// （默认实现为空操作），对应批次落盘后把默认实现接上即可。
//
// 来源：core/config/profile/doLoadConfig.ts
package profile

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// PackageIdentifier 标识配置包位置；URIType 为 "file" 时 FileURI 是本地路径或 URI。
type PackageIdentifier struct {
	URIType string  `json:"uriType"`
	FileURI string  `json:"fileUri"`
	Content *string `json:"content,omitempty"`
}

// YamlLoadOptions 是 YAML 加载钩子的入参。
type YamlLoadOptions struct {
	IDE                core.IDE
	IDESettings        core.IdeSettings
	IDEInfo            core.IdeInfo
	UniqueID           string
	LLMLogger          core.ILLMLogger
	OverrideConfigYaml any
	PackageIdentifier  PackageIdentifier
}

// JSONLoadOptions 是 JSON 加载钩子的入参。
type JSONLoadOptions struct {
	IDE                core.IDE
	IDESettings        core.IdeSettings
	IDEInfo            core.IdeInfo
	UniqueID           string
	LLMLogger          core.ILLMLogger
	OverrideConfigJson *core.SerializedTntConfig
}

// DoLoadConfigOptions 是加载入口的参数。
type DoLoadConfigOptions struct {
	IDE                      core.IDE
	LLMLogger                core.ILLMLogger
	OverrideConfigJson       *core.SerializedTntConfig
	OverrideConfigYaml       any
	ProfileID                string
	OverrideConfigYamlByPath string
	PackageIdentifier        PackageIdentifier
}

// 跨批次钩子；测试与后续接线可替换。
var (
	LoadTntConfigFromYamlFn = func(ctx context.Context, options YamlLoadOptions) (ConfigResult, error) {
		return ConfigResult{}, defaultYamlLoadPlaceholder()
	}
	LoadTntConfigFromJSONFn = func(ctx context.Context, options JSONLoadOptions) (ConfigResult, error) {
		return ConfigResult{}, nil
	}
	MigrateJSONSharedConfigFn = func(path string, ide core.IDE) {}
	LoadRulesFn               = func(ctx context.Context, ide core.IDE) ([]core.RuleWithSource, []coreconfig.ConfigValidationError, error) {
		return nil, nil, nil
	}
	ApplySettingsModelsFn = func(ctx context.Context, config *core.TntConfig, ide core.IDE, uniqueID string, llmLogger core.ILLMLogger) (string, map[string]string, []string) {
		return "", nil, nil
	}
	RectifySelectedModelsFn = func(config *core.TntConfig, profileID, defaultModel string, modelRoles map[string]string) *core.TntConfig {
		return config
	}
	MCPStatusesFn                       = func() []core.MCPServerStatus { return nil }
	GetConfigDependentToolDefinitionsFn = func(ctx context.Context, params core.ConfigDependentToolParams) []core.Tool {
		return nil
	}
	ConvertRuleToSlashCommandFn = func(rule core.RuleWithSource) (*core.SlashCommandWithSource, error) {
		return nil, fmt.Errorf("slash command conversion unavailable")
	}
	InitSlashCommandFn              = func() *core.SlashCommandWithSource { return nil }
	ShowDeprecatedProviderWarningFn = func(provider core.IContextProvider) {}
	TTSSetupFn                      = func(ctx context.Context) error { return nil }
)

func defaultYamlLoadPlaceholder() error {
	return nil
}

func localPathOrURIToPath(value string) string {
	if !strings.HasPrefix(value, "file://") {
		return value
	}
	trimmed := strings.TrimPrefix(value, "file://")
	if strings.HasPrefix(trimmed, "localhost/") {
		trimmed = strings.TrimPrefix(trimmed, "localhost")
	}
	if strings.HasPrefix(trimmed, "/") {
		return filepath.FromSlash(trimmed)
	}
	// vscode-remote 等 URI 不是本地文件；保持原样让调用方按 URI 处理。
	return value
}

// DoLoadConfig 执行完整的配置加载流程。
func DoLoadConfig(ctx context.Context, options DoLoadConfigOptions) (ConfigResult, error) {
	ide := options.IDE
	ideInfo, err := ide.GetIdeInfo(ctx)
	if err != nil {
		return ConfigResult{}, err
	}
	uniqueID, err := ide.GetUniqueID(ctx)
	if err != nil {
		return ConfigResult{}, err
	}
	ideSettings, err := ide.GetIdeSettings(ctx)
	if err != nil {
		return ConfigResult{}, err
	}

	configJSONPath := coreconfig.ConfigJsonPath()
	if _, err := os.Stat(configJSONPath); err == nil {
		MigrateJSONSharedConfigFn(configJSONPath, ide)
	}

	pathSource := options.OverrideConfigYamlByPath
	if pathSource == "" {
		pathSource = coreconfig.ConfigYamlPath()
	}
	configYamlPath := localPathOrURIToPath(pathSource)

	var result ConfigResult
	var loadErr error

	hasPreReadContent := options.PackageIdentifier.URIType == "file" && options.PackageIdentifier.Content != nil
	if options.OverrideConfigYaml != nil || hasPreReadContent || fileExists(configYamlPath) {
		result, loadErr = LoadTntConfigFromYamlFn(ctx, YamlLoadOptions{
			IDE:                ide,
			IDESettings:        ideSettings,
			IDEInfo:            ideInfo,
			UniqueID:           uniqueID,
			LLMLogger:          options.LLMLogger,
			OverrideConfigYaml: options.OverrideConfigYaml,
			PackageIdentifier:  options.PackageIdentifier,
		})
	} else {
		result, loadErr = LoadTntConfigFromJSONFn(ctx, JSONLoadOptions{
			IDE:                ide,
			IDESettings:        ideSettings,
			IDEInfo:            ideInfo,
			UniqueID:           uniqueID,
			LLMLogger:          options.LLMLogger,
			OverrideConfigJson: options.OverrideConfigJson,
		})
	}
	if loadErr != nil {
		return ConfigResult{}, loadErr
	}
	if result.ConfigLoadInterrupted || result.Config == nil {
		return ConfigResult{
			Errors:                result.Errors,
			Config:                result.Config,
			ConfigLoadInterrupted: true,
			ConfigName:            result.ConfigName,
		}, nil
	}

	errorsList := append([]coreconfig.ConfigValidationError(nil), result.Errors...)

	// settings 模型并入运行时表：显式覆盖的配置（程序/测试用）保持调用方声明不变。
	var settingsDefaultModel string
	var settingsModelRoles map[string]string
	if options.OverrideConfigYaml == nil && options.OverrideConfigJson == nil {
		defaultModel, roles, warnings := ApplySettingsModelsFn(ctx, result.Config, ide, uniqueID, options.LLMLogger)
		settingsDefaultModel = defaultModel
		settingsModelRoles = roles
		for _, warning := range warnings {
			errorsList = append(errorsList, coreconfig.ConfigValidationError{Fatal: false, Message: warning})
		}
	}

	rules, ruleErrors, rulesErr := LoadRulesFn(ctx, ide)
	if rulesErr != nil {
		return ConfigResult{}, rulesErr
	}
	errorsList = append(errorsList, ruleErrors...)
	result.Config.Rules = append(rules, result.Config.Rules...)

	// 可调用规则转换成 slash command
	for _, rule := range result.Config.Rules {
		if rule.Invokable != nil && *rule.Invokable {
			slashCommand, convertErr := ConvertRuleToSlashCommandFn(rule)
			if convertErr != nil {
				errorsList = append(errorsList, coreconfig.ConfigValidationError{
					Message: fmt.Sprintf("Error converting invokable rule %s to slash command: %s", rule.Name, convertErr.Error()),
					Fatal:   false,
				})
				continue
			}
			if slashCommand != nil {
				result.Config.SlashCommands = append(result.Config.SlashCommands, *slashCommand)
			}
		}
	}

	if initCommand := InitSlashCommandFn(); initCommand != nil {
		result.Config.SlashCommands = append(result.Config.SlashCommands, *initCommand)
	}

	// 已废弃 provider 的提示只展示一次
	globalContext := &util.GlobalContext{}
	for _, provider := range result.Config.ContextProviders {
		ShowDeprecatedProviderWarningFn(provider)
	}

	result.Config = RectifySelectedModelsFn(result.Config, options.ProfileID, settingsDefaultModel, settingsModelRoles)

	// MCP 服务器状态与工具
	mcpStatuses := MCPStatusesFn()
	result.Config.MCPServerStatuses = mcpStatuses
	for _, server := range mcpStatuses {
		for _, errMsg := range server.Errors {
			errorsList = append(errorsList, coreconfig.ConfigValidationError{Fatal: false, Message: errMsg})
		}
		if server.Status == "connected" {
			for _, tool := range server.Tools {
				result.Config.Tools = append(result.Config.Tools, core.Tool{
					DisplayTitle: server.Name + " " + tool.Name,
					Function: core.ToolFunction{
						Description: tool.Description,
						Name:        server.Name + "_" + tool.Name,
						Parameters: map[string]any{
							"type":       tool.InputSchema.Type,
							"properties": tool.InputSchema.Properties,
						},
					},
					FaviconURL:           server.FaviconURL,
					Readonly:             false,
					Type:                 "function",
					Group:                server.Name,
					OriginalFunctionName: tool.Name,
					McpMeta:              mapToMcpToolMeta(tool.Meta),
				})
			}
		}
	}

	isRemote, err := ide.IsWorkspaceRemote(ctx)
	if err != nil {
		return ConfigResult{}, err
	}
	modelName := ""
	if chatModel, ok := result.Config.SelectedModelByRole["chat"]; ok && chatModel != nil {
		modelName = ""
	}
	enableExperimentalTools := false
	if result.Config.Experimental != nil {
		enableExperimentalTools = result.Config.Experimental.EnableExperimentalTools
	}
	toolDefs := GetConfigDependentToolDefinitionsFn(ctx, core.ConfigDependentToolParams{
		Rules:                   result.Config.Rules,
		EnableExperimentalTools: enableExperimentalTools,
		IsRemote:                isRemote,
		ModelName:               modelName,
		IDE:                     ide,
	})
	result.Config.Tools = append(result.Config.Tools, toolDefs...)

	// 重复工具名检测
	toolCounts := map[string]int{}
	for _, tool := range result.Config.Tools {
		toolCounts[tool.Function.Name]++
	}
	toolNames := make([]string, 0, len(toolCounts))
	for name := range toolCounts {
		toolNames = append(toolNames, name)
	}
	sortStrings(toolNames)
	for _, toolName := range toolNames {
		if count := toolCounts[toolName]; count > 1 {
			errorsList = append(errorsList, coreconfig.ConfigValidationError{
				Fatal:   false,
				Message: fmt.Sprintf(`Duplicate (%d) tools named "%s" detected. Permissions will conflict and usage may be unpredictable`, count, toolName),
			})
		}
	}

	// 重复规则名检测
	ruleCounts := map[string]int{}
	for _, rule := range result.Config.Rules {
		if rule.Name != "" {
			ruleCounts[rule.Name]++
		}
	}
	ruleNames := make([]string, 0, len(ruleCounts))
	for name := range ruleCounts {
		ruleNames = append(ruleNames, name)
	}
	sortStrings(ruleNames)
	for _, ruleName := range ruleNames {
		if count := ruleCounts[ruleName]; count > 1 {
			errorsList = append(errorsList, coreconfig.ConfigValidationError{
				Fatal:   false,
				Message: fmt.Sprintf(`Duplicate (%d) rules named "%s" detected. This may cause unexpected behavior`, count, ruleName),
			})
		}
	}

	// VS Code 有 IDE 遥测设置；安全起见对 false 用 OR 语义。
	if (result.Config.AllowAnonymousTelemetry == nil || *result.Config.AllowAnonymousTelemetry) && ideInfo.IdeType == "vscode" {
		if enabled, err := ide.IsTelemetryEnabled(ctx); err == nil && !enabled {
			f := false
			result.Config.AllowAnonymousTelemetry = &f
		}
	}

	util.IdeInfoServiceStore.Setup(uniqueID, &ideInfo)
	_ = TTSSetupFn(ctx)
	_ = globalContext

	return ConfigResult{
		Config:                result.Config,
		Errors:                errorsList,
		ConfigLoadInterrupted: false,
		ConfigName:            result.ConfigName,
	}, nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func sortStrings(values []string) {
	if len(values) < 2 {
		return
	}
	// 简单插入排序即可（集合很小），避免额外依赖。
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

// 保留 encoding/json 供未来 MCP 状态序列化使用。
var _ = json.Valid

func mapToMcpToolMeta(meta map[string]any) *core.McpToolMeta {
	if meta == nil {
		return nil
	}
	result := &core.McpToolMeta{}
	if raw, ok := meta["ui"].(map[string]any); ok {
		if resourceURI, ok := raw["resourceUri"].(string); ok {
			result.UI = &core.McpToolMetaUI{ResourceURI: resourceURI}
		}
	}
	if resourceURI, ok := meta["ui/resourceUri"].(string); ok {
		result.ResourceURIKey = resourceURI
	}
	return result
}
