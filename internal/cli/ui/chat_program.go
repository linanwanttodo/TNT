// Bubble Tea 根程序：把 TUIChat（渲染与按键）与聊天控制器（由 wire 注入的
// ChatBridge）接成一个可交互的终端循环。
// 来源：extensions/cli/src/ui/AppRoot.tsx 与 TUIChat.tsx 的渲染壳。
package ui

import (
	"time"

	"github.com/charmbracelet/bubbletea"

	"github.com/linanwanttodo/TNT/internal/core/session"
)

// ChatBridge 是 TUI 与聊天状态机之间的回调集合；wire 包用 hooks.UseChat 实现。
type ChatBridge struct {
	// Start 在首帧前调用，用于发送初始提示词。
	Start func()
	// Submit 处理用户提交的输入。
	Submit func(text string)
	// Interrupt 中止正在进行的回合。
	Interrupt func()
	// Sync 把控制器状态同步到 TUIChat。
	Sync func(chat *TUIChat)
}

// ChatBridgeFactory 由 wire 包装配。
var ChatBridgeFactory func(props TUIRootProps) *ChatBridge

type chatTickMsg struct{}

type chatTUIModel struct {
	props     TUIRootProps
	chat      *TUIChat
	bridge    *ChatBridge
	lastCtrlC time.Time
}

func newChatTUIModel(props TUIRootProps) *chatTUIModel {
	chat := NewTUIChat(TUIChatProps{
		RemoteURL:         props.RemoteURL,
		RemoteToken:       props.RemoteToken,
		InitialPrompt:     props.InitialPrompt,
		Resume:            props.Resume,
		SessionID:         props.SessionID,
		Fork:              props.Fork,
		MaxSteps:          props.MaxSteps,
		AdditionalRules:   props.AdditionalRules,
		AdditionalPrompts: props.AdditionalPrompts,
	})
	var bridge *ChatBridge
	if ChatBridgeFactory != nil {
		bridge = ChatBridgeFactory(props)
	}
	model := &chatTUIModel{props: props, chat: chat, bridge: bridge}
	chat.OnSubmit = func(text string) {
		if bridge != nil && bridge.Submit != nil {
			bridge.Submit(text)
		}
	}
	chat.OnInterrupt = func() {
		if bridge != nil && bridge.Interrupt != nil {
			bridge.Interrupt()
		}
	}
	return model
}

func (m *chatTUIModel) Init() tea.Cmd {
	if m.bridge != nil && m.bridge.Start != nil {
		go m.bridge.Start()
	}
	return tea.Tick(80*time.Millisecond, func(time.Time) tea.Msg { return chatTickMsg{} })
}

func (m *chatTUIModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.chat.Props.Columns = msg.Width
		m.chat.Props.Rows = msg.Height
	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			if m.chat.IsWaitingForResponse || m.chat.IsCompacting {
				m.chat.OnInterrupt()
				return m, nil
			}
			if time.Since(m.lastCtrlC) <= time.Second {
				return m, tea.Quit
			}
			m.lastCtrlC = time.Now()
			m.chat.StatusMessage = "Press Ctrl+C again to exit"
			return m, nil
		}
		input, key := keyMsgToLo18(msg)
		m.chat.HandleKey(input, key)
	case tea.MouseMsg:
		m.handleMouse(msg)
	case chatTickMsg:
		if m.bridge != nil && m.bridge.Sync != nil {
			m.bridge.Sync(m.chat)
		}
		return m, tea.Tick(80*time.Millisecond, func(time.Time) tea.Msg { return chatTickMsg{} })
	}
	return m, nil
}

func (m *chatTUIModel) handleMouse(msg tea.MouseMsg) {
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		m.chat.HandleKey("", lo18Key{WheelUp: true})
	case tea.MouseButtonWheelDown:
		m.chat.HandleKey("", lo18Key{WheelDown: true})
	case tea.MouseButtonLeft:
		if msg.Action == tea.MouseActionPress {
			m.chat.ClickRow(msg.Y + 1)
		}
	}
}

func (m *chatTUIModel) View() string {
	return m.chat.View()
}

// keyMsgToLo18 把 Bubble Tea 按键翻译成 TUIChat 使用的 lo18Key。
func keyMsgToLo18(msg tea.KeyMsg) (string, lo18Key) {
	key := lo18Key{}
	switch msg.Type {
	case tea.KeyRunes:
		return string(msg.Runes), lo18Key{Input: string(msg.Runes), Meta: msg.Alt}
	case tea.KeySpace:
		return " ", lo18Key{Input: " "}
	case tea.KeyEnter:
		key.Return = true
	case tea.KeyEsc:
		key.Escape = true
	case tea.KeyBackspace, tea.KeyCtrlH:
		key.Backspace = true
	case tea.KeyDelete:
		key.Delete = true
	case tea.KeyUp:
		key.UpArrow = true
	case tea.KeyDown:
		key.DownArrow = true
	case tea.KeyLeft:
		key.LeftArrow = true
	case tea.KeyRight:
		key.RightArrow = true
	case tea.KeyTab:
		key.Tab = true
	case tea.KeyShiftTab:
		key.Tab = true
		key.ShiftTab = true
	case tea.KeyPgUp:
		key.PageUp = true
	case tea.KeyPgDown:
		key.PageDown = true
	case tea.KeyEnd:
		key.CtrlEnd = true
	case tea.KeyCtrlU:
		return "u", lo18Key{Input: "u", Ctrl: true}
	default:
		if msg.Alt {
			return "", lo18Key{Meta: true}
		}
	}
	return "", key
}

// selectorModel 把 SessionSelector 包进一个终止于选中的 Bubble Tea 模型。
type selectorModel struct {
	selector   *SessionSelector
	selectedID string
	selected   bool
}

func (m *selectorModel) Init() tea.Cmd { return nil }

func (m *selectorModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	if key.Type == tea.KeyCtrlC {
		return m, tea.Quit
	}
	input, lkey := keyMsgToLo18(key)
	m.selector.HandleKey(input, lkey)
	if m.selected {
		return m, tea.Quit
	}
	return m, nil
}

func (m *selectorModel) View() string { return m.selector.View() }

// RunSessionSelector 运行交互式会话选择器；返回选中的会话 id 与是否选中。
func RunSessionSelector(sessions []session.ExtendedSessionMetadata) (string, bool) {
	model := &selectorModel{}
	model.selector = NewSessionSelector(SessionSelectorProps{
		Sessions: sessions,
		OnSelect: func(id string) {
			model.selectedID = id
			model.selected = true
		},
		OnExit: func() {},
	})
	if _, err := tea.NewProgram(model).Run(); err != nil {
		return "", false
	}
	return model.selectedID, model.selected
}
