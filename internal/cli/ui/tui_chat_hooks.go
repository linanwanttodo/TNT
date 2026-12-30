// TUIChat 的服务订阅与 /clear、配置重载处理：两者都会重置界面展示。
// TS 版是两个 React hook；Go 版是普通函数，宿主在模型初始化时调用。
//
// 来源：extensions/cli/src/ui/TUIChat.hooks.ts
package ui

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/cli/protocol"
	corehooks "github.com/linanwanttodo/TNT/internal/core/hooks"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

// TUIChatServicesResult 是 TUIChat 依赖的服务集合与就绪状态。
type TUIChatServicesResult struct {
	Config          *coreservices.ConfigServiceState
	Model           *coreservices.ModelServiceState
	MCP             *coreservices.MCPServiceState
	APIClient       *coreservices.ApiClientServiceState
	Update          *coreservices.UpdateServiceState
	ToolPermissions *coreservices.ToolPermissionServiceState
	AllReady        bool
	IsRemoteMode    bool
}

// UseTUIChatServices 读取六个服务在容器里的当前状态（对应 TS 的 useServices 订阅）。
func UseTUIChatServices(remoteURL string) TUIChatServicesResult {
	names := []string{"config", "model", "mcp", "apiClient", "update", "toolPermissions"}
	container := coreservices.ServiceContainerInstance
	result := TUIChatServicesResult{IsRemoteMode: remoteURL != "", AllReady: true}
	for _, name := range names {
		res := container.GetSync(name)
		if !container.IsReady(name) {
			result.AllReady = false
		}
		if res.State == coreservices.ServiceStateError || res.State == coreservices.ServiceStateIdle {
			if res.State == coreservices.ServiceStateIdle {
				result.AllReady = false
			}
		}
		switch name {
		case "config":
			if state, ok := res.Value.(*coreservices.ConfigServiceState); ok {
				result.Config = state
			} else if state, ok := res.Value.(coreservices.ConfigServiceState); ok {
				result.Config = &state
			}
		case "model":
			if state, ok := res.Value.(*coreservices.ModelServiceState); ok {
				result.Model = state
			} else if state, ok := res.Value.(coreservices.ModelServiceState); ok {
				result.Model = &state
			}
		case "mcp":
			if state, ok := res.Value.(*coreservices.MCPServiceState); ok {
				result.MCP = state
			} else if state, ok := res.Value.(coreservices.MCPServiceState); ok {
				result.MCP = &state
			}
		case "apiClient":
			if state, ok := res.Value.(*coreservices.ApiClientServiceState); ok {
				result.APIClient = state
			} else if state, ok := res.Value.(coreservices.ApiClientServiceState); ok {
				result.APIClient = &state
			}
		case "update":
			if state, ok := res.Value.(*coreservices.UpdateServiceState); ok {
				result.Update = state
			} else if state, ok := res.Value.(coreservices.UpdateServiceState); ok {
				result.Update = &state
			}
		case "toolPermissions":
			if state, ok := res.Value.(*coreservices.ToolPermissionServiceState); ok {
				result.ToolPermissions = state
			} else if state, ok := res.Value.(coreservices.ToolPermissionServiceState); ok {
				result.ToolPermissions = &state
			}
		}
	}
	return result
}

// TUIChatHandlers 是 /clear 与配置重载的共享处理器。
type TUIChatHandlers struct {
	HandleClear         func()
	HandleReload        func()
	ResetChatHistoryRef *func()
}

// NewTUIChatHandlers 构造处理器；resetChatHistory 在重载时被调用，可随后续状态更新替换。
func NewTUIChatHandlers(setShowIntroMessage func(bool), bumpStaticRefresh func(), resetTranscript func()) *TUIChatHandlers {
	handlers := &TUIChatHandlers{ResetChatHistoryRef: new(func())}
	handlers.HandleClear = func() {
		protocol.LiveHubSingleton.NotifySessionChanged()
		if setShowIntroMessage != nil {
			setShowIntroMessage(true)
		}
		if resetTranscript != nil {
			resetTranscript()
		}
		if bumpStaticRefresh != nil {
			bumpStaticRefresh()
		}
	}
	handlers.HandleReload = func() {
		corehooks.FireConfigChange(context.Background(), "reload", "")
		if handlers.ResetChatHistoryRef != nil && *handlers.ResetChatHistoryRef != nil {
			(*handlers.ResetChatHistoryRef)()
		}
		if setShowIntroMessage != nil {
			setShowIntroMessage(false)
		}
		if resetTranscript != nil {
			resetTranscript()
		}
	}
	return handlers
}
