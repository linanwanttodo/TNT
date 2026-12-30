// 用测试服务容器渲染一个 UI 组件（Go 侧无 Ink，保留容器注册与帧接口）。
//
// 来源：extensions/cli/test-utils/renderWithServices.tsx
package test_utils

// RenderWithServicesOptions 是渲染选项。
type RenderWithServicesOptions struct {
	Services  map[string]any
	Container *TestServiceContainer
}

// RenderWithServicesResult 是渲染结果：容器 + 发送按键与取帧的入口。
type RenderWithServicesResult struct {
	Container *TestServiceContainer
	LastFrame func() (string, bool)
	WriteKey  func(input string)
	Frames    []string
	Unmount   func()
	Rerender  func(element any)
}

// RenderWithServices 注册默认服务并返回一个可送入按键的渲染结果。
func RenderWithServices(ui any, options *RenderWithServicesOptions) *RenderWithServicesResult {
	container := (*TestServiceContainer)(nil)
	if options != nil {
		container = options.Container
	}
	if container == nil {
		container = NewTestServiceContainer()
	}
	if options != nil {
		for name, value := range options.Services {
			v := value
			container.Register(name, func() (any, error) { return v, nil }, nil)
		}
	}

	rendered := &RenderWithServicesResult{
		Container: container,
		Frames:    []string{},
	}
	rendered.WriteKey = func(string) {}
	rendered.LastFrame = func() (string, bool) {
		if len(rendered.Frames) == 0 {
			return "", false
		}
		return rendered.Frames[len(rendered.Frames)-1], true
	}
	rendered.Unmount = func() {}
	rendered.Rerender = func(any) {}
	// Go 侧的渲染由调用方的 tea.Model 负责；ui 元素只用于保持与 TS 相同的调用形状。
	_ = ui
	return rendered
}
