// 配置服务：加载配置文件与命令行注入的模型/MCP/规则/prompt，合并 markdown 规则，
// 提供切换、重载与配置路径更新，并通知容器重载依赖服务。
//
// 来源：core/services/ConfigService.ts
package services

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/commands"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/interfaces"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/markdown"
)

// ConfigServiceInit 是配置服务初始化参数。
type ConfigServiceInit struct {
	ConfigPath            *string
	APIClient             config.DefaultApiInterface
	AgentFileState        AgentFileServiceState
	InjectedConfigOptions *commands.BaseCommandOptions
	IsHeadless            *bool
}

// ConfigService 管理配置状态与加载。
type ConfigService struct {
	BaseService[ConfigServiceState]
	configSourceType string
}

// NewConfigService 创建配置服务。
func NewConfigService() *ConfigService {
	service := &ConfigService{}
	service.InitBase("ConfigService", ConfigServiceState{Config: nil, ConfigPath: nil, SelectedModel: nil})
	return service
}

// GetDependencies 声明依赖 auth / apiClient / agentFile。
func (s *ConfigService) GetDependencies() []string {
	return []string{ServiceNameAuth, ServiceNameAPIClient, ServiceNameAgentFile}
}

// ConfigAdditionalBlocks 是命令行注入的附加配置块。
type ConfigAdditionalBlocks struct {
	PackageIdentifiers []config.PackageIdentifier
	Additional         map[string]any
}

func toConfigPackageIdentifier(id interfaces.PackageIdentifier) config.PackageIdentifier {
	return config.PackageIdentifier{URIType: id.URIType, FileURI: id.FileURI}
}

// GetAdditionalBlocksFromOptions 从命令行选项与 agent 文件提取注入块。
func (s *ConfigService) GetAdditionalBlocksFromOptions(injected *commands.BaseCommandOptions, agentFileState *AgentFileServiceState) ConfigAdditionalBlocks {
	injectedIDs := []config.PackageIdentifier{}
	additional := map[string]any{
		"name":       "hidden",
		"version":    "1.0.0",
		"rules":      []any{},
		"mcpServers": []any{},
		"prompts":    []any{},
	}
	options := commands.BaseCommandOptions{}
	if injected != nil {
		options = *injected
	}
	s.processModels(options.Model, agentFileState, &injectedIDs)
	s.processMcpServers(options.Mcp, agentFileState, &injectedIDs, additional)
	s.processAgentFileRules(agentFileState, &injectedIDs)
	s.processRulesAndPrompts(options.Rule, options.Prompt, &injectedIDs, additional)
	s.processAgentFilePrompt(agentFileState, additional)
	return ConfigAdditionalBlocks{PackageIdentifiers: injectedIDs, Additional: additional}
}

func (s *ConfigService) processModels(models []string, agentFileState *AgentFileServiceState, packageIdentifiers *[]config.PackageIdentifier) {
	allModels := append([]string{}, models...)
	if agentFileState != nil && agentFileState.AgentFile != nil && agentFileState.AgentFile.Model != nil && *agentFileState.AgentFile.Model != "" {
		allModels = append(allModels, *agentFileState.AgentFile.Model)
	}
	for _, model := range allModels {
		func() {
			defer func() {
				if r := recover(); r != nil {
					util.GetLogger().Warn(fmt.Sprintf("Failed to add model \"%s\": %v", model, r))
				}
			}()
			*packageIdentifiers = append(*packageIdentifiers, toConfigPackageIdentifier(interfaces.DecodePackageIdentifier(model)))
		}()
	}
}

func parsedAgentTools(agentFileState *AgentFileServiceState) *markdown.ParsedAgentTools {
	if agentFileState == nil || agentFileState.ParsedTools == nil {
		return nil
	}
	if parsed, ok := agentFileState.ParsedTools.(*markdown.ParsedAgentTools); ok {
		return parsed
	}
	if parsed, ok := agentFileState.ParsedTools.(markdown.ParsedAgentTools); ok {
		return &parsed
	}
	return nil
}

func parsedAgentRules(agentFileState *AgentFileServiceState) []string {
	if agentFileState == nil || agentFileState.ParsedRules == nil {
		return nil
	}
	if rules, ok := agentFileState.ParsedRules.([]string); ok {
		return rules
	}
	return nil
}

func (s *ConfigService) processMcpServers(mcps []string, agentFileState *AgentFileServiceState, packageIdentifiers *[]config.PackageIdentifier, additional map[string]any) {
	allMcps := append([]string{}, mcps...)
	if parsed := parsedAgentTools(agentFileState); parsed != nil {
		allMcps = append(allMcps, parsed.MCPServers...)
	}
	for _, mcp := range allMcps {
		func() {
			defer func() {
				if r := recover(); r != nil {
					util.GetLogger().Warn(fmt.Sprintf("Failed to add MCP server \"%s\": %v", mcp, r))
				}
			}()
			if strings.HasPrefix(mcp, "http://") || strings.HasPrefix(mcp, "https://") {
				host := mcp
				if schemeIndex := strings.Index(mcp, "://"); schemeIndex >= 0 {
					rest := mcp[schemeIndex+3:]
					if slash := strings.IndexAny(rest, "/?"); slash >= 0 {
						rest = rest[:slash]
					}
					host = rest
				}
				servers, _ := additional["mcpServers"].([]any)
				additional["mcpServers"] = append(servers, map[string]any{"name": host, "url": mcp})
			} else {
				*packageIdentifiers = append(*packageIdentifiers, toConfigPackageIdentifier(interfaces.DecodePackageIdentifier(mcp)))
			}
		}()
	}
}

func (s *ConfigService) processAgentFileRules(agentFileState *AgentFileServiceState, packageIdentifiers *[]config.PackageIdentifier) {
	for _, rule := range parsedAgentRules(agentFileState) {
		*packageIdentifiers = append(*packageIdentifiers, toConfigPackageIdentifier(interfaces.DecodePackageIdentifier(rule)))
	}
}

func (s *ConfigService) processRulesAndPrompts(rules, prompts []string, packageIdentifiers *[]config.PackageIdentifier, additional map[string]any) {
	all := append(append([]string{}, rules...), prompts...)
	for _, item := range all {
		if config.IsStringRule(item) {
			current, _ := additional["rules"].([]any)
			additional["rules"] = append(current, item)
		} else {
			*packageIdentifiers = append(*packageIdentifiers, toConfigPackageIdentifier(interfaces.DecodePackageIdentifier(item)))
		}
	}
}

func (s *ConfigService) processAgentFilePrompt(agentFileState *AgentFileServiceState, additional map[string]any) {
	if agentFileState == nil || agentFileState.AgentFile == nil || agentFileState.AgentFile.Prompt == "" {
		return
	}
	agentFile := agentFileState.AgentFile
	prompt := map[string]any{
		"name":   "Agent prompt (" + agentFile.Name + ")",
		"prompt": agentFile.Prompt,
	}
	if agentFile.Description != nil {
		prompt["description"] = *agentFile.Description
	}
	prompts, _ := additional["prompts"].([]any)
	additional["prompts"] = append(prompts, prompt)
}

// AddDefaultChatModelIfNone 无 chat 模型且 headless 时报错；交互模式原样返回。
func (s *ConfigService) AddDefaultChatModelIfNone(configuration config.AssistantUnrolled, isHeadless bool) (config.AssistantUnrolled, error) {
	hasChatModel := false
	for _, model := range configuration.Models {
		if model.Roles == nil || containsString(model.Roles, "chat") {
			hasChatModel = true
			break
		}
	}
	if !hasChatModel && isHeadless {
		return configuration, &ConfigServiceError{Message: i18n.T("services.noModelHeadless", nil)}
	}
	return configuration, nil
}

// ConfigServiceError 是配置服务错误。
type ConfigServiceError struct{ Message string }

func (e *ConfigServiceError) Error() string { return e.Message }

func (s *ConfigService) loadConfig(init ConfigServiceInit) (ConfigServiceState, error) {
	blocks := s.GetAdditionalBlocksFromOptions(init.InjectedConfigOptions, &init.AgentFileState)
	result, err := config.LoadConfiguration(context.Background(), init.ConfigPath, init.APIClient, blocks.PackageIdentifiers, init.IsHeadless)
	if err != nil {
		return ConfigServiceState{}, err
	}
	merged := result.Config
	entries := make([]config.ModelEntry, 0, len(merged.Models))
	for _, model := range merged.Models {
		entries = append(entries, config.ModelEntry{Provider: model.Provider, Model: model.Model})
	}
	if err := config.AssertModelChoices(entries); err != nil {
		return ConfigServiceState{}, err
	}
	// 把附加块与 markdown 规则合并进 assistant 配置；config.AssistantUnrolled 目前只保留
	// models，规则/提示词/MCP 字段待 config 包补充结构后由 JSON 合并保留。
	if mergedMap, mapErr := assistantToMap(merged); mapErr == nil {
		for _, key := range []string{"rules", "prompts", "mcpServers"} {
			if extra, ok := blocks.Additional[key].([]any); ok && len(extra) > 0 {
				existing, _ := mergedMap[key].([]any)
				mergedMap[key] = append(existing, extra...)
			}
		}
		markdownRules := agent.LoadMarkdownRulesWithMetadata()
		if len(markdownRules) > 0 {
			existing, _ := mergedMap["rules"].([]any)
			ruleContents := map[string]struct{}{}
			for _, item := range existing {
				if text, ok := item.(string); ok {
					ruleContents[text] = struct{}{}
				} else if obj, ok := item.(map[string]any); ok {
					if text, ok := obj["rule"].(string); ok {
						ruleContents[text] = struct{}{}
					}
				}
			}
			for _, rule := range markdownRules {
				if _, exists := ruleContents[rule.Rule]; exists {
					continue
				}
				existing = append(existing, map[string]any{"rule": rule.Rule})
			}
			mergedMap["rules"] = existing
		}
		if converted, convErr := mapToAssistant(mergedMap); convErr == nil {
			merged = converted
		}
	}
	headless := init.IsHeadless != nil && *init.IsHeadless
	withModel, err := s.AddDefaultChatModelIfNone(merged, headless)
	if err != nil {
		return ConfigServiceState{}, err
	}
	var resolvedConfigPath *string
	if init.ConfigPath != nil {
		resolvedConfigPath = init.ConfigPath
	} else if result.Source.Type == "local-config-yaml" {
		path := config.DefaultConfigPath()
		resolvedConfigPath = &path
	}
	s.configSourceType = result.Source.Type
	util.GetLogger().Debug("ConfigService initialized successfully")
	state := ConfigServiceState{Config: &withModel, ConfigPath: resolvedConfigPath, SelectedModel: result.SelectedModel}
	s.updateState(state)
	return s.CurrentState(), nil
}

func assistantToMap(assistant config.AssistantUnrolled) (map[string]any, error) {
	encoded, err := json.Marshal(assistant)
	if err != nil {
		return nil, err
	}
	parsed := map[string]any{}
	if err := json.Unmarshal(encoded, &parsed); err != nil {
		return nil, err
	}
	return parsed, nil
}

func mapToAssistant(source map[string]any) (config.AssistantUnrolled, error) {
	encoded, err := json.Marshal(source)
	if err != nil {
		return config.AssistantUnrolled{}, err
	}
	var assistant config.AssistantUnrolled
	if err := json.Unmarshal(encoded, &assistant); err != nil {
		return config.AssistantUnrolled{}, err
	}
	return assistant, nil
}

// DoInitialize 初始化配置服务。
func (s *ConfigService) DoInitialize(init ConfigServiceInit) (ConfigServiceState, error) {
	return s.loadConfig(init)
}

// Initialize 包装初始化。
func (s *ConfigService) Initialize(init ConfigServiceInit) (ConfigServiceState, error) {
	return s.RunInitialize(func() (ConfigServiceState, error) {
		return s.DoInitialize(init)
	})
}

// SwitchConfig 切换到新配置。
func (s *ConfigService) SwitchConfig(init ConfigServiceInit) (ConfigServiceState, error) {
	util.GetLogger().Debug("Switching configuration", map[string]any{"to": init.ConfigPath})
	state, err := s.loadConfig(init)
	if err != nil {
		util.GetLogger().Error("Failed to switch configuration:", err)
		s.Emit("error", err)
		return ConfigServiceState{}, err
	}
	return state, nil
}

// Reload 重新加载当前配置。
func (s *ConfigService) Reload(init ConfigServiceInit) (ConfigServiceState, error) {
	var explicitPath *string
	if s.configSourceType == "cli-flag" {
		explicitPath = s.CurrentState().ConfigPath
	}
	_, statErr := os.Stat(config.DefaultConfigPath())
	hasDefaultFile := s.configSourceType == "local-config-yaml" || statErr == nil
	if explicitPath == nil && !hasDefaultFile {
		return ConfigServiceState{}, &ConfigServiceError{Message: i18n.T("services.noConfigPathForReload", nil)}
	}
	util.GetLogger().Debug("Reloading current configuration")
	init.ConfigPath = explicitPath
	return s.SwitchConfig(init)
}

// UpdateConfigPath 更新配置路径并通知依赖服务重载。
func (s *ConfigService) UpdateConfigPath(newConfigPath *string) error {
	util.GetLogger().Debug("Updating config path", map[string]any{"to": newConfigPath})
	apiClientValue, err := ServiceContainerInstance.Get(ServiceNameAPIClient)
	if err != nil {
		return err
	}
	var apiClient any
	if state, ok := apiClientValue.(ApiClientServiceState); ok {
		apiClient = state.APIClient
	} else if state, ok := apiClientValue.(*ApiClientServiceState); ok && state != nil {
		apiClient = state.APIClient
	}
	if apiClient == nil {
		return &ConfigServiceError{Message: i18n.T("services.apiClientUnavailable", nil)}
	}
	agentFileState := AgentFileServiceState{}
	if value, err := ServiceContainerInstance.Get(ServiceNameAgentFile); err == nil {
		if state, ok := value.(AgentFileServiceState); ok {
			agentFileState = state
		}
	}
	toolPermissionsState := ToolPermissionServiceState{}
	if value, err := ServiceContainerInstance.Get(ServiceNameToolPermissions); err == nil {
		if state, ok := value.(ToolPermissionServiceState); ok {
			toolPermissionsState = state
		}
	}
	headless := toolPermissionsState.IsHeadless
	_, err = s.loadConfig(ConfigServiceInit{
		AgentFileState:        agentFileState,
		APIClient:             apiClient,
		ConfigPath:            newConfigPath,
		InjectedConfigOptions: &commands.BaseCommandOptions{},
		IsHeadless:            &headless,
	})
	if err != nil {
		util.GetLogger().Error("Failed to update configuration path:", err)
		s.Emit("error", err)
		return err
	}
	if _, err := ServiceContainerInstance.Reload(ServiceNameModel); err != nil {
		return err
	}
	if _, err := ServiceContainerInstance.Reload(ServiceNameMCP); err != nil {
		return err
	}
	util.GetLogger().Debug("Configuration path updated successfully", map[string]any{"newConfigPath": newConfigPath})
	return nil
}

func (s *ConfigService) updateState(state ConfigServiceState) {
	s.SetCurrentState(state)
	ServiceContainerInstance.Set(ServiceNameConfig, s.CurrentState())
}

// SetState 更新状态并写入容器。
func (s *ConfigService) SetState(state ConfigServiceState) {
	s.updateState(state)
}

// GetState 返回当前状态。
func (s *ConfigService) GetState() ConfigServiceState {
	return s.CurrentState()
}
