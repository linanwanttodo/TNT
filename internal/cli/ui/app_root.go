// 应用根组件：对应 TS 里包在 TUIChat 外的 Keypress / Navigation / KeyMatchers 三层 Provider。
// Go/Bubble Tea 没有 React 上下文，这里把三个 Provider 的状态保存为根模型字段，
// 子聊天模型由外部装配（NewTUIChatModel 钩子或 SetChat），Update/View 透传。
//
// 来源：extensions/cli/src/ui/AppRoot.tsx
package ui

import (
	tea "github.com/charmbracelet/bubbletea"
)

// AppRootProps 是启动 TUI 的参数（与 TS AppRootProps 对齐）。
type AppRootProps struct {
	RemoteURL         string
	RemoteToken       string
	ConfigPath        string
	InitialPrompt     string
	Resume            bool
	SessionID         string
	Fork              string
	MaxSteps          *int
	AdditionalRules   []string
	AdditionalPrompts []string
	KeyMatchers       any
	KeyBindingConfig  any
}

// TUIChatFactory 由子批次 18.2（TUIChat.tsx）装配；未注入时根模型仅渲染空视图。
var TUIChatFactory func(props AppRootProps) tea.Model

// AppRootModel 是根组件模型。
type AppRootModel struct {
	props           AppRootProps
	chat            tea.Model
	keypressEnabled bool
	keyMatchers     any
	keyMakerConfig  any
	navigation      string
}

// NewAppRootModel 创建根模型；如果 TUIChatFactory 已装配则立即构造子模型。
func NewAppRootModel(props AppRootProps) *AppRootModel {
	model := &AppRootModel{
		props:           props,
		keypressEnabled: true,
		keyMatchers:     props.KeyMatchers,
		keyMakerConfig:  props.KeyBindingConfig,
		navigation:      "chat",
	}
	if TUIChatFactory != nil {
		model.chat = TUIChatFactory(props)
	}
	return model
}

// SetChat 注入子聊天模型。
func (m *AppRootModel) SetChat(chat tea.Model) {
	m.chat = chat
}

func (m *AppRootModel) Init() tea.Cmd {
	if m.chat != nil {
		return m.chat.Init()
	}
	return nil
}

func (m *AppRootModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.chat == nil {
		return m, nil
	}
	next, cmd := m.chat.Update(msg)
	m.chat = next
	return m, cmd
}

func (m *AppRootModel) View() string {
	if m.chat == nil {
		return ""
	}
	return m.chat.View()
}
