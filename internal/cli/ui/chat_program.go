// Bubble Tea 根程序：把 TUIChat（渲染与按键）与聊天控制器（由 wire 注入的
// ChatBridge）接成一个可交互的终端循环。
// 来源：extensions/cli/src/ui/AppRoot.tsx 与 TUIChat.tsx 的渲染壳。
package ui

import (
	"path/filepath"
	"time"

	"github.com/charmbracelet/bubbletea"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

// ChatBridge 是 TUI 与聊天状态机之间的回调集合；wire 包用 hooks.UseChat 实现。
type ChatBridge struct {
	// Start 在首帧前调用，用于发送初始提示词。
	Start func()
	// Submit 处理用户提交的输入。
	Submit func(text string)
	// SubmitImages 处理带剪贴板图片的输入。
	SubmitImages func(text string, images map[string][]byte)
	// Interrupt 中止正在进行的回合。
	Interrupt func()
	// Sync 把控制器状态同步到 TUIChat。
	Sync func(chat *TUIChat)
	// PermissionResponse 回答工具权限请求。
	PermissionResponse func(requestID string, approved bool, createPolicy, stopStream, forSession *bool)
	// QuizAnswer 回答问答请求。
	QuizAnswer func(requestID, answer string, isCustomAnswer bool, answers []coreservices.QuizItemAnswer)
	// CommandInputAnswer 回答等待标准输入的命令。
	CommandInputAnswer func(requestID, value string)
	// CommandInputCancel 取消等待标准输入的命令。
	CommandInputCancel func(requestID string)
	// Updates 在有状态变化时发出信号（容量 1，非阻塞）；nil 时退回定时轮询。
	Updates <-chan struct{}
	// OpenScreen 打开导航屏幕（由 TUI 模型实现）。
	OpenScreen func(id string)
	// ShowStatusMessage 显示会过期的状态消息（由 TUI 模型实现）。
	ShowStatusMessage func(message string)
	// SelectSession 切换当前会话（会话选择器的选中动作）。
	SelectSession func(sessionID string)
	// TreeEntry 把对话移动到会话树条目（树选择器的选中动作）。
	TreeEntry func(entryID, mode string)
	// ShowDiff 打开差异查看屏。
	ShowDiff func(diffContent string)
	// FileAttached 记录 @ 补全附带的文件。
	FileAttached func(filePath, content string)
}

// ChatBridgeFactory 由 wire 包装配。
var ChatBridgeFactory func(props TUIRootProps) *ChatBridge

type chatTickMsg struct{}
type chatUpdateMsg struct{}

// fallbackPollInterval 是事件推送之外的兜底轮询间隔（仅防丢失通知，不承担流式刷新）。
const fallbackPollInterval = 250 * time.Millisecond

// waitForUpdate 等下一次状态变化事件；没有事件通道时返回 nil，只保留兜底 tick。
func waitForUpdate(updates <-chan struct{}) tea.Cmd {
	if updates == nil {
		return nil
	}
	return func() tea.Msg {
		<-updates
		return chatUpdateMsg{}
	}
}

type chatTUIModel struct {
	props     TUIRootProps
	chat      *TUIChat
	bridge    *ChatBridge
	lastCtrlC time.Time
	light     *TerminalStatusLight
	lastTitle SessionStatus
	titleName string
	ticking   bool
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
	chat.KeyMatchers = props.KeyMatchers
	chat.KeyBindingConfig = props.KeyBindingConfig
	var bridge *ChatBridge
	if ChatBridgeFactory != nil {
		bridge = ChatBridgeFactory(props)
	}
	model := &chatTUIModel{props: props, chat: chat, bridge: bridge, light: NewTerminalStatusLight()}
	if bridge != nil {
		bridge.OpenScreen = chat.OpenScreen
		bridge.ShowStatusMessage = chat.SetStatusMessage
		bridge.ShowDiff = chat.ShowDiff
	}
	chat.OnSubmit = func(text string) {
		if bridge != nil && bridge.Submit != nil {
			bridge.Submit(text)
		}
	}
	chat.OnFileAttached = func(filePath, content string) {
		if bridge != nil && bridge.FileAttached != nil {
			bridge.FileAttached(filePath, content)
		}
	}
	chat.OnSubmitImages = func(text string, images map[string][]byte) {
		if bridge != nil && bridge.SubmitImages != nil {
			bridge.SubmitImages(text, images)
		} else if bridge != nil && bridge.Submit != nil {
			bridge.Submit(text)
		}
	}
	chat.OnInterrupt = func() {
		if bridge != nil && bridge.Interrupt != nil {
			bridge.Interrupt()
		}
	}
	chat.OnPermissionResponse = func(requestID string, approved bool, createPolicy, stopStream, forSession *bool) {
		if bridge != nil && bridge.PermissionResponse != nil {
			bridge.PermissionResponse(requestID, approved, createPolicy, stopStream, forSession)
		}
	}
	chat.OnQuizAnswer = func(requestID, answer string, isCustomAnswer bool, answers []coreservices.QuizItemAnswer) {
		if bridge != nil && bridge.QuizAnswer != nil {
			bridge.QuizAnswer(requestID, answer, isCustomAnswer, answers)
		}
	}
	chat.OnCommandInputAnswer = func(requestID, value string) {
		if bridge != nil && bridge.CommandInputAnswer != nil {
			bridge.CommandInputAnswer(requestID, value)
		}
	}
	chat.OnCommandInputCancel = func(requestID string) {
		if bridge != nil && bridge.CommandInputCancel != nil {
			bridge.CommandInputCancel(requestID)
		}
	}
	chat.OnSessionSelect = func(sessionID string) {
		if bridge != nil && bridge.SelectSession != nil {
			bridge.SelectSession(sessionID)
		}
	}
	chat.OnTreeEntry = func(entryID, mode string) {
		if bridge != nil && bridge.TreeEntry != nil {
			bridge.TreeEntry(entryID, mode)
		}
	}
	return model
}

func (m *chatTUIModel) Init() tea.Cmd {
	m.sync()
	m.updateTitle()
	if m.bridge != nil && m.bridge.Start != nil {
		go m.bridge.Start()
	}
	if m.bridge == nil {
		return m.scheduleTick()
	}
	return tea.Batch(m.scheduleTick(), waitForUpdate(m.bridge.Updates))
}

// needsTick 报告界面是否处于需要定时刷新的动态状态：回合运行/压缩（spinner）、
// 状态消息 TTL 到期清理、语音录音与转写波形。空闲时不需要任何定时重绘。
func (m *chatTUIModel) needsTick() bool {
	if m.chat.IsWaitingForResponse || m.chat.IsCompacting || m.chat.StatusMessage != "" {
		return true
	}
	if m.chat.Voice != nil {
		phase := m.chat.Voice.Phase()
		return phase == "recording" || phase == "transcribing"
	}
	return false
}

// scheduleTick 在需要动态刷新（或没有事件通道可依赖）时挂起下一次兜底 tick；
// 已有 tick 在途时不重复挂链。
func (m *chatTUIModel) scheduleTick() tea.Cmd {
	if m.ticking {
		return nil
	}
	if m.bridge != nil && m.bridge.Updates != nil && !m.needsTick() {
		return nil
	}
	m.ticking = true
	return tea.Tick(fallbackPollInterval, func(time.Time) tea.Msg { return chatTickMsg{} })
}

func (m *chatTUIModel) sync() {
	if m.bridge != nil && m.bridge.Sync != nil {
		m.bridge.Sync(m.chat)
	}
}

// updateTitle 把回合状态写进终端标题（OSC 0），运行中由 TerminalStatusLight 交替半圆。
func (m *chatTUIModel) updateTitle() {
	status := SessionStatusIdle
	if m.chat.IsWaitingForResponse || m.chat.IsCompacting {
		status = SessionStatusWorking
	}
	name := filepath.Base(m.chat.Props.Directory)
	if status == m.lastTitle && name == m.titleName {
		return
	}
	m.lastTitle = status
	m.titleName = name
	m.light.Update(status, name)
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
			if m.chat.InputBuffer != "" {
				m.chat.ClearInput()
				return m, nil
			}
			if time.Since(m.lastCtrlC) <= time.Second {
				if m.light != nil {
					m.light.Stop()
				}
				return m, tea.Quit
			}
			m.lastCtrlC = time.Now()
			m.chat.SetStatusMessage("Press Ctrl+C again to exit")
			return m, m.scheduleTick()
		}
		input, key := keyMsgToLo18(msg)
		m.chat.HandleKey(input, key)
		if m.chat.ConsumeExitRequest() {
			if m.light != nil {
				m.light.Stop()
			}
			return m, tea.Quit
		}
	case tea.MouseMsg:
		m.handleMouse(msg)
	case chatUpdateMsg:
		m.sync()
		m.updateTitle()
		return m, tea.Batch(waitForUpdate(m.bridge.Updates), m.scheduleTick())
	case chatTickMsg:
		m.ticking = false
		m.chat.advanceSpinner()
		m.sync()
		m.updateTitle()
		return m, m.scheduleTick()
	}
	return m, m.scheduleTick()
}

func (m *chatTUIModel) handleMouse(msg tea.MouseMsg) {
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		m.chat.HandleKey("", lo18Key{WheelUp: true})
	case tea.MouseButtonWheelDown:
		m.chat.HandleKey("", lo18Key{WheelDown: true})
	case tea.MouseButtonLeft:
		switch msg.Action {
		case tea.MouseActionPress:
			if m.chat.HandleComposerMouse(msg.Y, msg.X, "press") {
				return
			}
			m.chat.ClickRow(msg.Y + 1)
		case tea.MouseActionMotion:
			m.chat.HandleComposerMouse(msg.Y, msg.X, "drag")
		case tea.MouseActionRelease:
			m.chat.HandleComposerMouse(msg.Y, msg.X, "release")
		}
	}
}

func (m *chatTUIModel) View() string {
	return m.chat.View()
}

// keyMsgToLo18 把 Bubble Tea 按键翻译成 TUIChat 使用的 lo18Key：修饰键、
// 方向键（含 Shift/Ctrl）与控制键全部保留，交给 KeyMatchers 判断命令。
func keyMsgToLo18(msg tea.KeyMsg) (string, lo18Key) {
	if msg.Type == tea.KeyRunes {
		text := string(msg.Runes)
		return text, lo18Key{Input: text, Meta: msg.Alt, Shift: msg.Alt && false}
	}
	if msg.Type == tea.KeySpace {
		return " ", lo18Key{Input: " ", Meta: msg.Alt}
	}
	key := lo18Key{Meta: msg.Alt}
	if msg.Alt && msg.Type >= tea.KeyCtrlA && msg.Type <= tea.KeyCtrlZ {
		key.Ctrl = true
	}
	switch msg.Type {
	case tea.KeyEnter:
		key.Return = true
		if msg.String() == "shift+enter" {
			key.Shift = true
		}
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
	case tea.KeyShiftUp:
		key.UpArrow = true
		key.Shift = true
	case tea.KeyShiftDown:
		key.DownArrow = true
		key.Shift = true
	case tea.KeyShiftLeft:
		key.LeftArrow = true
		key.Shift = true
	case tea.KeyShiftRight:
		key.RightArrow = true
		key.Shift = true
	case tea.KeyCtrlLeft, tea.KeyCtrlShiftLeft:
		key.LeftArrow = true
		key.Ctrl = true
		key.Shift = msg.Type == tea.KeyCtrlShiftLeft
	case tea.KeyCtrlRight, tea.KeyCtrlShiftRight:
		key.RightArrow = true
		key.Ctrl = true
		key.Shift = msg.Type == tea.KeyCtrlShiftRight
	case tea.KeyHome:
		key.Home = true
	case tea.KeyEnd:
		key.End = true
	case tea.KeyShiftHome, tea.KeyCtrlShiftHome:
		key.Home = true
		key.Shift = true
		key.Ctrl = msg.Type == tea.KeyCtrlShiftHome
	case tea.KeyShiftEnd:
		key.End = true
		key.Shift = true
	case tea.KeyTab:
		key.Tab = true
	case tea.KeyShiftTab:
		key.Tab = true
		key.ShiftTab = true
		key.Shift = true
	case tea.KeyPgUp:
		key.PageUp = true
	case tea.KeyPgDown:
		key.PageDown = true
	case tea.KeyCtrlEnd:
		key.CtrlEnd = true
		key.End = true
		key.Ctrl = true
	case tea.KeyCtrlHome:
		key.Home = true
		key.Ctrl = true
	default:
		if letter, ok := ctrlLetterFor(msg.Type); ok {
			return letter, lo18Key{Input: letter, Ctrl: true, Meta: msg.Alt}
		}
		if msg.Alt {
			return "", lo18Key{Meta: true}
		}
	}
	return "", key
}

// ctrlLetterFor 把 Ctrl+字母的 KeyType 映射回小写字母。
func ctrlLetterFor(keyType tea.KeyType) (string, bool) {
	switch keyType {
	case tea.KeyCtrlA:
		return "a", true
	case tea.KeyCtrlB:
		return "b", true
	case tea.KeyCtrlC:
		return "c", true
	case tea.KeyCtrlD:
		return "d", true
	case tea.KeyCtrlE:
		return "e", true
	case tea.KeyCtrlF:
		return "f", true
	case tea.KeyCtrlG:
		return "g", true
	case tea.KeyCtrlJ:
		return "j", true
	case tea.KeyCtrlK:
		return "k", true
	case tea.KeyCtrlL:
		return "l", true
	case tea.KeyCtrlN:
		return "n", true
	case tea.KeyCtrlO:
		return "o", true
	case tea.KeyCtrlP:
		return "p", true
	case tea.KeyCtrlQ:
		return "q", true
	case tea.KeyCtrlR:
		return "r", true
	case tea.KeyCtrlS:
		return "s", true
	case tea.KeyCtrlT:
		return "t", true
	case tea.KeyCtrlU:
		return "u", true
	case tea.KeyCtrlV:
		return "v", true
	case tea.KeyCtrlW:
		return "w", true
	case tea.KeyCtrlX:
		return "x", true
	case tea.KeyCtrlY:
		return "y", true
	case tea.KeyCtrlZ:
		return "z", true
	}
	return "", false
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
