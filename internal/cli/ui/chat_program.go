// Bubble Tea 根程序：把 TUIChat（渲染与按键）与聊天控制器（由 wire 注入的
// ChatBridge）接成一个可交互的终端循环。
// 来源：extensions/cli/src/ui/AppRoot.tsx 与 TUIChat.tsx 的渲染壳。
package ui

import (
	"os"
	"path/filepath"
	"time"

	"charm.land/bubbletea/v2"

	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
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
	// OpenReport 打开文本报告屏（/status、/doctor、/cost、/agents）。
	OpenReport func(title, body string)
	// FileAttached 记录 @ 补全附带的文件。
	FileAttached func(filePath, content string)
}

// ChatBridgeFactory 由 wire 包装配。
var ChatBridgeFactory func(props TUIRootProps) *ChatBridge

type chatTickMsg struct{}
type chatUpdateMsg struct{}
type bannerTickMsg struct{}

// bannerTickInterval 是启动页字标动画的帧间隔；只在启动页可见时循环，离开即停 tick。
const bannerTickInterval = BrandAnimationIntervalMs * time.Millisecond

// bannerAnimationAllowed 报告启动页是否播放字标动画：仅 TTY、未设
// TNT_NO_ANIMATION=1 / NO_COLOR、且未要求减少动态效果时播放。
func bannerAnimationAllowed() bool {
	if stdoutIsTTY == nil || !stdoutIsTTY() {
		return false
	}
	if os.Getenv("TNT_NO_ANIMATION") == "1" || os.Getenv("NO_COLOR") != "" {
		return false
	}
	return !PrefersReducedMotion(nil)
}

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
	props      TUIRootProps
	chat       *TUIChat
	bridge     *ChatBridge
	lastCtrlC  time.Time
	light      *TerminalStatusLight
	lastTitle  SessionStatus
	titleName  string
	ticking    bool
	lastScreen string
}

func newChatTUIModel(props TUIRootProps) *chatTUIModel {
	// 重启后把持久化的 /think 选择恢复到内存，状态栏首帧就显示已选档位。
	session.RestoreReasoningOverride()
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
	model := &chatTUIModel{props: props, chat: chat, bridge: bridge, light: NewTerminalStatusLight(), lastScreen: chat.NavScreen}
	if bridge != nil {
		bridge.OpenScreen = chat.OpenScreen
		bridge.ShowStatusMessage = chat.SetStatusMessage
		bridge.ShowDiff = chat.ShowDiff
		bridge.OpenReport = chat.OpenReport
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
	cmds := []tea.Cmd{m.scheduleTick()}
	if m.bridge != nil {
		cmds = append(cmds, waitForUpdate(m.bridge.Updates))
	}
	if bannerAnimationAllowed() {
		m.chat.bannerFrame = 1
		cmds = append(cmds, m.scheduleBannerTick())
	}
	return tea.Batch(cmds...)
}

func (m *chatTUIModel) scheduleBannerTick() tea.Cmd {
	return tea.Tick(bannerTickInterval, func(time.Time) tea.Msg { return bannerTickMsg{} })
}

// stopBannerAnimation 立刻定格到静态终帧；启动页被内容替换后不再挂新的 tick。
func (m *chatTUIModel) stopBannerAnimation() {
	if m.chat != nil {
		m.chat.bannerFrame = 0
	}
}

// bannerContentChanged 报告启动页内容是否已变化（开始打字、出现历史或滚动）。
func (m *chatTUIModel) bannerContentChanged() bool {
	c := m.chat
	return c.InputBuffer != "" || len(c.ChatHistory) > 0 || c.IsWaitingForResponse || c.IsCompacting ||
		c.scrollTop > 0 || !c.following
}

// needsTick 报告界面是否处于需要定时刷新的动态状态：回合运行/压缩（spinner）、
// 状态消息 TTL 到期清理、语音录音与转写波形。空闲时不需要任何定时重绘。
func (m *chatTUIModel) needsTick() bool {
	if m.chat.IsWaitingForResponse || m.chat.IsCompacting || m.chat.StatusMessage != "" || m.chat.copyToast != "" {
		return true
	}
	if ticker, ok := m.chat.navModel.(interface{ NeedsTick() bool }); ok && ticker.NeedsTick() {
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
	if current := session.GetCurrentSession(); current.Title != "" && current.Title != config.DefaultSessionTitle {
		name = current.Title
	}
	if status == m.lastTitle && name == m.titleName {
		return
	}
	m.lastTitle = status
	m.titleName = name
	m.light.Update(status, name)
}

// screenChangeCmd 在进出全屏屏幕时整屏清一次，避免旧帧（启动字标等）残留在新屏幕上。
func (m *chatTUIModel) screenChangeCmd() tea.Cmd {
	screen := m.chat.NavScreen
	if screen == m.lastScreen {
		return nil
	}
	m.lastScreen = screen
	return func() tea.Msg { return tea.ClearScreen() }
}

func (m *chatTUIModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.chat.Props.Columns = msg.Width
		m.chat.Props.Rows = msg.Height
	case tea.KeyPressMsg:
		m.stopBannerAnimation()
		if msg.String() == "ctrl+c" {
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
			m.chat.SetStatusMessage(i18n.T("ui.pressCtrlCAgain", nil))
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
		return m, tea.Batch(m.scheduleTick(), m.screenChangeCmd())
	case tea.PasteMsg:
		m.stopBannerAnimation()
		if m.chat.modal == nil && !m.chat.ActiveScreen() {
			m.chat.insertPasteText(msg.Content)
		} else {
			m.chat.HandleKey(msg.Content, lo18Key{Input: msg.Content})
		}
	case tea.MouseMsg:
		m.handleMouse(msg)
	case chatUpdateMsg:
		m.sync()
		m.updateTitle()
		if m.bannerContentChanged() {
			m.stopBannerAnimation()
		}
		return m, tea.Batch(waitForUpdate(m.bridge.Updates), m.scheduleTick(), m.screenChangeCmd())
	case bannerTickMsg:
		if m.chat.bannerFrame != 0 && m.chat.advanceBannerFrame() {
			return m, m.scheduleBannerTick()
		}
		return m, m.scheduleTick()
	case chatTickMsg:
		m.ticking = false
		m.chat.advanceSpinner()
		m.sync()
		m.updateTitle()
		return m, tea.Batch(m.scheduleTick(), m.screenChangeCmd())
	}
	return m, tea.Batch(m.scheduleTick(), m.screenChangeCmd())
}

func (m *chatTUIModel) handleMouse(msg tea.MouseMsg) {
	mouse := msg.Mouse()
	// 菜单打开时鼠标只服务于菜单：移动高亮、点击执行、滚轮忽略（与上下文菜单的模态一致）。
	if m.chat.contextMenu != nil {
		switch msg.(type) {
		case tea.MouseClickMsg:
			if mouse.Button == tea.MouseRight {
				m.chat.CloseContextMenu()
				return
			}
			if mouse.Button == tea.MouseLeft {
				m.chat.HandleContextMenuMouse(mouse.Y, mouse.X, "press")
				return
			}
		case tea.MouseMotionMsg:
			m.chat.HandleContextMenuMouse(mouse.Y, mouse.X, "move")
			return
		}
	}
	switch mouse.Button {
	case tea.MouseWheelUp:
		m.chat.HandleKey("", lo18Key{WheelUp: true})
	case tea.MouseWheelDown:
		m.chat.HandleKey("", lo18Key{WheelDown: true})
	case tea.MouseRight:
		if _, ok := msg.(tea.MouseClickMsg); ok {
			m.chat.HandleRightClick(mouse.Y, mouse.X)
		}
	case tea.MouseLeft:
		switch msg.(type) {
		case tea.MouseClickMsg:
			if m.chat.modal != nil {
				if m.chat.HandleModalMouse(mouse.Y, mouse.X, "press") {
					return
				}
				return
			}
			if m.chat.HandleScreenMouse(mouse.Y, mouse.X, "press") {
				return
			}
			if m.chat.HandleComposerMouse(mouse.Y, mouse.X, "press") {
				return
			}
			if m.chat.HandleTranscriptMouse(mouse.Y, mouse.X, "press") {
				return
			}
			m.chat.ClickRow(mouse.Y + 1)
		case tea.MouseMotionMsg:
			if !m.chat.HandleScreenMouse(mouse.Y, mouse.X, "drag") {
				if !m.chat.HandleComposerMouse(mouse.Y, mouse.X, "drag") {
					m.chat.HandleTranscriptMouse(mouse.Y, mouse.X, "drag")
				}
			}
		case tea.MouseReleaseMsg:
			if m.chat.HandleScreenMouse(mouse.Y, mouse.X, "release") {
				return
			}
			if !m.chat.HandleComposerMouse(mouse.Y, mouse.X, "release") {
				m.chat.HandleTranscriptMouse(mouse.Y, mouse.X, "release")
			}
		}
	case tea.MouseNone:
		// 没有按键的移动就是悬停：高亮建议面板候选行。
		if _, ok := msg.(tea.MouseMotionMsg); ok {
			m.chat.HandleSuggestionHover(mouse.Y)
		}
	}
}

func (m *chatTUIModel) View() tea.View {
	v := tea.NewView(m.chat.View())
	v.AltScreen = alternateScreenEnabledFn()
	// 鼠标捕获会挡住终端自带的拖选；Ctrl+T 或 TNT_ENABLE_MOUSE=0 把鼠标还给终端。
	v.MouseMode = tea.MouseModeCellMotion
	if !m.chat.mouseCapture {
		v.MouseMode = tea.MouseModeNone
	}
	return v
}

// keyMsgToLo18 把 Bubble Tea 按键翻译成 TUIChat 使用的 lo18Key：修饰键、
// 方向键（含 Shift/Ctrl）与控制键全部保留，交给 KeyMatchers 判断命令。
func keyMsgToLo18(msg tea.KeyPressMsg) (string, lo18Key) {
	mod := msg.Mod
	alt := mod.Contains(tea.ModAlt)
	ctrl := mod.Contains(tea.ModCtrl)
	shift := mod.Contains(tea.ModShift)
	if msg.Code == tea.KeySpace && !ctrl && !alt {
		return " ", lo18Key{Input: " ", Shift: shift}
	}
	if msg.Text != "" && !ctrl {
		text := msg.Text
		return text, lo18Key{Input: text, Meta: alt}
	}
	key := lo18Key{Meta: alt, Ctrl: ctrl, Shift: shift}
	switch msg.Code {
	case tea.KeyEnter:
		key.Return = true
	case tea.KeyEsc:
		key.Escape = true
	case tea.KeyBackspace:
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
	case tea.KeyHome:
		key.Home = true
	case tea.KeyEnd:
		key.End = true
		if ctrl && !shift {
			key.CtrlEnd = true
		}
	case tea.KeyTab:
		key.Tab = true
		if shift {
			key.ShiftTab = true
		}
	case tea.KeyPgUp:
		key.PageUp = true
	case tea.KeyPgDown:
		key.PageDown = true
	default:
		if ctrl {
			if letter, ok := ctrlLetterFor(msg.Code); ok {
				if letter == "h" {
					key.Backspace = true
					return "", key
				}
				return letter, lo18Key{Input: letter, Ctrl: true, Meta: alt, Shift: shift}
			}
		}
		if alt {
			return "", lo18Key{Meta: true}
		}
	}
	return "", key
}

// ctrlLetterFor 把 Ctrl+字母的按键码映射回小写字母。
func ctrlLetterFor(code rune) (string, bool) {
	if code >= 'a' && code <= 'z' {
		return string(code), true
	}
	if code >= 'A' && code <= 'Z' {
		return string(code + ('a' - 'A')), true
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
	var key tea.KeyPressMsg
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		key = msg
	case tea.PasteMsg:
		key = tea.KeyPressMsg{Text: msg.Content}
	default:
		return m, nil
	}
	if key.String() == "ctrl+c" {
		return m, tea.Quit
	}
	input, lkey := keyMsgToLo18(key)
	m.selector.HandleKey(input, lkey)
	if m.selected {
		return m, tea.Quit
	}
	return m, nil
}

func (m *selectorModel) View() tea.View { return tea.NewView(m.selector.View()) }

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
