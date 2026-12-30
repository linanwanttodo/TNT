// 工具权限服务：CLI 围绕 PermissionEngine 的服务包装，镜像引擎状态到服务容器，
// 并根据 agent 文件与 MCP 连接生成代理策略。
//
// 来源：core/services/ToolPermissionService.ts
package services

import (
	"reflect"

	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/markdown"
)

// InitializeToolServiceOverrides 是初始化时的运行时覆盖项。
type InitializeToolServiceOverrides struct {
	Allow      []string
	Ask        []string
	Exclude    []string
	Mode       permissions.PermissionMode
	IsHeadless *bool
}

// permissionRuleAdapter 把 settings 规则仓库适配为权限引擎的 RuleRepository。
type permissionRuleAdapter struct {
	repository *config.SettingsRuleRepository
}

func (a *permissionRuleAdapter) LoadPolicies() []permissions.ToolPermissionPolicy {
	raw := a.repository.LoadPolicies()
	policies := make([]permissions.ToolPermissionPolicy, 0, len(raw))
	for _, item := range raw {
		tool, _ := item["pattern"].(string)
		if tool == "" {
			tool, _ = item["tool"].(string)
		}
		effect, _ := item["effect"].(string)
		if effect == "" {
			effect, _ = item["permission"].(string)
		}
		policies = append(policies, permissions.ToolPermissionPolicy{
			Tool:       tool,
			Permission: permissions.PermissionPolicy(effect),
		})
	}
	return policies
}

func (a *permissionRuleAdapter) AppendAllowRule(rule string) error {
	return a.repository.AppendAllowRule(rule)
}

// ToolPermissionService 包装权限引擎。
type ToolPermissionService struct {
	BaseService[ToolPermissionServiceState]
	engineInstance *permissions.PermissionEngine
}

// NewToolPermissionService 创建工具权限服务。
func NewToolPermissionService() *ToolPermissionService {
	service := &ToolPermissionService{}
	service.InitBase("ToolPermissionService", ToolPermissionServiceState{
		Permissions: permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{}},
		CurrentMode: "auto",
		IsHeadless:  false,
	})
	return service
}

// Engine 懒构造权限引擎（构造规则仓库会触发一次性设置迁移，不能在导入期执行）。
func (s *ToolPermissionService) Engine() *permissions.PermissionEngine {
	if s.engineInstance == nil {
		repository := config.PermissionRuleRepository("")
		s.engineInstance = permissions.NewPermissionEngine(permissions.PermissionEngineOptions{
			Mode:           "auto",
			Boundary:       permissions.DefaultWorkspaceBoundary,
			CheckContext:   &permissions.CliPermissionCheckContext,
			Approvals:      permissions.CliSessionApprovalStore,
			Manager:        permissions.ToolPermissionManagerInstance,
			RuleRepository: &permissionRuleAdapter{repository: repository},
			Logger:         util.GetLogger(),
		})
	}
	return s.engineInstance
}

func (s *ToolPermissionService) updateState(next ToolPermissionServiceState) {
	s.SetCurrentState(next)
	ServiceContainerInstance.Set(ServiceNameToolPermissions, s.CurrentState())
}

// GetDependencies 声明依赖 agentFile / mcp。
func (s *ToolPermissionService) GetDependencies() []string {
	return []string{ServiceNameAgentFile, ServiceNameMCP}
}

func (s *ToolPermissionService) syncFromEngine() ToolPermissionServiceState {
	state := s.Engine().State()
	next := ToolPermissionServiceState{
		Permissions: state.Permissions,
		CurrentMode: state.CurrentMode,
		IsHeadless:  s.CurrentState().IsHeadless,
	}
	s.updateState(next)
	return s.CurrentState()
}

// RefreshFromEngine 把引擎当前策略表镜像到服务状态。
func (s *ToolPermissionService) RefreshFromEngine() ToolPermissionServiceState {
	return s.syncFromEngine()
}

// GetState 返回状态；引擎侧重新解析后惰性镜像。
func (s *ToolPermissionService) GetState() ToolPermissionServiceState {
	engine := s.Engine()
	engineState := engine.State()
	current := s.CurrentState()
	if !reflect.DeepEqual(engineState.Permissions.Policies, current.Permissions.Policies) ||
		engineState.CurrentMode != current.CurrentMode {
		s.syncFromEngine()
	}
	return s.CurrentState()
}

// GenerateAgentFilePolicies 依据 agent 文件工具清单生成权限策略。
func (s *ToolPermissionService) GenerateAgentFilePolicies(agentFileState *AgentFileServiceState, mcpServiceState *MCPServiceState) []permissions.ToolPermissionPolicy {
	if agentFileState == nil || agentFileState.ParsedTools == nil {
		return []permissions.ToolPermissionPolicy{{Tool: "*", Permission: "allow"}}
	}
	var parsedTools *markdown.ParsedAgentTools
	switch typed := agentFileState.ParsedTools.(type) {
	case *markdown.ParsedAgentTools:
		parsedTools = typed
	case markdown.ParsedAgentTools:
		parsedTools = &typed
	}
	if parsedTools == nil {
		return []permissions.ToolPermissionPolicy{{Tool: "*", Permission: "allow"}}
	}
	policies := []permissions.ToolPermissionPolicy{}
	var servers []MCPConnectionInfo
	if mcpServiceState != nil {
		servers = mcpServiceState.Connections
	}
	for _, mcpServer := range parsedTools.MCPServers {
		var server *MCPConnectionInfo
		for index := range servers {
			if servers[index].Config.SourceSlug != "" && servers[index].Config.SourceSlug == mcpServer {
				server = &servers[index]
				break
			}
		}
		if server == nil {
			util.GetLogger().Warn("No connected MCP server found ")
			continue
		}
		specificTools := []markdown.AgentToolReference{}
		for _, tool := range parsedTools.Tools {
			if tool.MCPServer != "" && tool.ToolName != "" && tool.MCPServer == mcpServer {
				specificTools = append(specificTools, tool)
			}
		}
		if len(specificTools) > 0 {
			specificSet := map[string]struct{}{}
			for _, tool := range specificTools {
				specificSet[tool.ToolName] = struct{}{}
				policies = append(policies, permissions.ToolPermissionPolicy{Tool: tool.ToolName, Permission: "allow"})
			}
			for _, tool := range server.Tools {
				name, _ := tool["name"].(string)
				if _, mentioned := specificSet[name]; !mentioned {
					policies = append(policies, permissions.ToolPermissionPolicy{Tool: name, Permission: "exclude"})
				}
			}
		}
	}
	hasMcp := len(parsedTools.MCPServers) > 0
	specificBuiltIns := []string{}
	for _, tool := range parsedTools.Tools {
		if tool.MCPServer == "" && tool.ToolName != "" {
			specificBuiltIns = append(specificBuiltIns, tool.ToolName)
		}
	}
	if len(specificBuiltIns) > 0 || (hasMcp && !parsedTools.AllBuiltIn) {
		specificBuiltInSet := map[string]struct{}{}
		for _, tool := range specificBuiltIns {
			specificBuiltInSet[tool] = struct{}{}
			policies = append(policies, permissions.ToolPermissionPolicy{Tool: tool, Permission: "allow"})
		}
		for _, name := range tools.BuiltInToolNamesList {
			if _, mentioned := specificBuiltInSet[name]; !mentioned {
				policies = append(policies, permissions.ToolPermissionPolicy{Tool: name, Permission: "exclude"})
			}
		}
	}
	policies = append(policies, permissions.ToolPermissionPolicy{Tool: "*", Permission: "allow"})
	return policies
}

// InitializeSync 同步初始化权限引擎。
func (s *ToolPermissionService) InitializeSync(runtimeOverrides *InitializeToolServiceOverrides, agentFileServiceState *AgentFileServiceState, mcpServiceState *MCPServiceState) ToolPermissionServiceState {
	if runtimeOverrides != nil && runtimeOverrides.IsHeadless != nil {
		state := s.CurrentState()
		state.IsHeadless = *runtimeOverrides.IsHeadless
		s.updateState(state)
	}
	engine := s.Engine()
	if runtimeOverrides != nil {
		engine.SetFlagOverrides(permissions.PermissionFlagOverrides{
			Allow: runtimeOverrides.Allow, Ask: runtimeOverrides.Ask, Exclude: runtimeOverrides.Exclude,
		})
	} else {
		engine.SetFlagOverrides(permissions.PermissionFlagOverrides{})
	}
	if agentFileServiceState != nil && agentFileServiceState.AgentFile != nil {
		engine.SetAgentPolicies(s.GenerateAgentFilePolicies(agentFileServiceState, mcpServiceState), true)
	} else {
		engine.SetAgentPolicies(nil, false)
	}
	if runtimeOverrides != nil && runtimeOverrides.Mode != "" {
		engine.SwitchMode(runtimeOverrides.Mode)
	} else {
		engine.Reload()
	}
	s.MarkInitialized(true)
	return s.syncFromEngine()
}

// DoInitialize 初始化。
func (s *ToolPermissionService) DoInitialize(runtimeOverrides *InitializeToolServiceOverrides, agentFileServiceState *AgentFileServiceState, mcpServiceState *MCPServiceState) ToolPermissionServiceState {
	return s.InitializeSync(runtimeOverrides, agentFileServiceState, mcpServiceState)
}

// Initialize 包装初始化。
func (s *ToolPermissionService) Initialize(runtimeOverrides *InitializeToolServiceOverrides, agentFileServiceState *AgentFileServiceState, mcpServiceState *MCPServiceState) (ToolPermissionServiceState, error) {
	return s.RunInitialize(func() (ToolPermissionServiceState, error) {
		return s.DoInitialize(runtimeOverrides, agentFileServiceState, mcpServiceState), nil
	})
}

// GetPermissions 返回当前权限策略。
func (s *ToolPermissionService) GetPermissions() permissions.ToolPermissions {
	return s.GetState().Permissions
}

// UpdatePermissions 设置代理策略并同步。
func (s *ToolPermissionService) UpdatePermissions(newPolicies []permissions.ToolPermissionPolicy) {
	s.Engine().SetAgentPolicies(newPolicies, true)
	s.syncFromEngine()
	util.GetLogger().Debug("Updated tool permissions with " + itoa(len(newPolicies)) + " policies")
}

// SwitchMode 切换权限模式并发出 modeChanged 事件。
func (s *ToolPermissionService) SwitchMode(newMode permissions.PermissionMode) ToolPermissionServiceState {
	currentMode := s.CurrentState().CurrentMode
	util.GetLogger().Debug("Switching from mode '" + string(currentMode) + "' to '" + string(newMode) + "'")
	s.Engine().SwitchMode(newMode)
	s.Emit("modeChanged", newMode, currentMode)
	return s.syncFromEngine()
}

// GetCurrentMode 返回当前模式。
func (s *ToolPermissionService) GetCurrentMode() permissions.PermissionMode {
	return s.Engine().CurrentMode()
}

// IsHeadless 返回是否 headless。
func (s *ToolPermissionService) IsHeadless() bool {
	return s.CurrentState().IsHeadless
}

// ReloadPermissions 重载设置规则。
func (s *ToolPermissionService) ReloadPermissions() {
	s.Engine().Reload()
	s.syncFromEngine()
}

// IsReady 始终就绪。
func (s *ToolPermissionService) IsReady() bool { return true }
