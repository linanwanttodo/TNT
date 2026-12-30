// UI 测试上下文：给 TUI 组件测试提供一套通用的服务/聊天替身。
//
// 来源：extensions/cli/test-utils/ui-test-context.ts
package test_utils

import "errors"

// ServiceResultStub 是 useService 替身返回的结果形态。
type ServiceResultStub struct {
	Value  any
	State  string
	Error  error
	Reload func() error
}

// ServicesStub 是 useServices 替身返回的聚合形态。
type ServicesStub struct {
	Services map[string]any
	Loading  bool
	Error    error
	AllReady bool
}

// ChatStub 是 useChat 替身返回的形态。
type ChatStub struct {
	Messages             []any
	SetMessages          func([]any)
	ChatHistory          []any
	SetChatHistory       func([]any)
	IsWaitingForResponse bool
	ResponseStartTime    *int64
	InputMode            bool
	AttachedFiles        []any
	HandleUserMessage    func(string) error
	HandleInterrupt      func()
	HandleFileAttached   func(any)
	ResetChatHistory     func()
}

// ServiceContainerStub 是服务容器替身（未注册服务返回 error 结果）。
type ServiceContainerStub struct {
	allReady bool
}

// GetSync 返回未注册的错误结果。
func (s *ServiceContainerStub) GetSync(serviceName string) ServiceResultStub {
	return ServiceResultStub{
		State: "error",
		Value: nil,
		Error: errors.New("Service '" + serviceName + "' not registered"),
	}
}

// IsReady 返回 whether all services are ready。
func (s *ServiceContainerStub) IsReady() bool { return s.allReady }

// UITestContext 是一份 UI 测试上下文（TS 的 vi.fn 在 Go 里换成可调用字段）。
type UITestContext struct {
	MockUseService       func(name string) ServiceResultStub
	MockUseServices      func() ServicesStub
	MockUseChat          func() ChatStub
	MockServiceContainer *ServiceContainerStub
	Cleanup              func()
}

// UITestContextOptions 是 createUITestContext 的入参。
type UITestContextOptions struct {
	ServiceValue         any
	ServiceState         string
	Services             map[string]any
	AllServicesReady     bool
	ChatMessages         []any
	IsWaitingForResponse bool
}

// defaultFileIndex 是与 TS 一致的默认 FileIndexService 替身。
func defaultFileIndex() map[string]any {
	return map[string]any{
		"files": []any{
			map[string]any{"path": "README.md", "displayName": "README.md"},
			map[string]any{"path": "src/index.ts", "displayName": "src/index.ts"},
			map[string]any{"path": "package.json", "displayName": "package.json"},
		},
		"isIndexing": false,
		"error":      nil,
	}
}

// CreateUITestContext 构造带通用 UI 替身的测试上下文。
func CreateUITestContext(options UITestContextOptions) *UITestContext {
	state := options.ServiceState
	if state == "" {
		state = "idle"
	}
	chatMessages := options.ChatMessages
	if chatMessages == nil {
		chatMessages = []any{}
	}

	services := map[string]any{"fileIndex": defaultFileIndex()}
	for name, value := range options.Services {
		services[name] = value
	}

	noopReload := func() error { return nil }
	mockUseService := func(string) ServiceResultStub {
		return ServiceResultStub{Value: options.ServiceValue, State: state, Error: nil, Reload: noopReload}
	}
	mockUseServices := func() ServicesStub {
		return ServicesStub{Services: services, Loading: !options.AllServicesReady, Error: nil, AllReady: options.AllServicesReady}
	}
	mockUseChat := func() ChatStub {
		return ChatStub{
			Messages:             chatMessages,
			SetMessages:          func([]any) {},
			ChatHistory:          []any{},
			SetChatHistory:       func([]any) {},
			IsWaitingForResponse: options.IsWaitingForResponse,
			ResponseStartTime:    nil,
			InputMode:            true,
			AttachedFiles:        []any{},
			HandleUserMessage:    func(string) error { return nil },
			HandleInterrupt:      func() {},
			HandleFileAttached:   func(any) {},
			ResetChatHistory:     func() {},
		}
	}

	return &UITestContext{
		MockUseService:  mockUseService,
		MockUseServices: mockUseServices,
		MockUseChat:     mockUseChat,
		MockServiceContainer: &ServiceContainerStub{
			allReady: options.AllServicesReady,
		},
		// TS 的 cleanup 只清 vi mock；Go 无全局 mock 状态，保留空操作以对齐调用点。
		Cleanup: func() {},
	}
}

// MinimalTestContext 是单元测试用的最小上下文。
type MinimalTestContext struct {
	Cleanup func()
}

// CreateMinimalTestContext 返回不带 UI 替身的最小上下文。
func CreateMinimalTestContext() *MinimalTestContext {
	return &MinimalTestContext{Cleanup: func() {}}
}
