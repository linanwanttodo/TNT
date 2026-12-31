// TUI 聊天主界面：横幅/欢迎语、对话记录视口、状态行与输入区。
// TS 版是 React 组件树（TUIChat + Composer + MainContent）；Go 版把这些
// 状态集中到一个模型里，渲染成等宽纯文本行，按键与滚轮/点击由 HandleKey 处理。
//
// 来源：extensions/cli/src/ui/TUIChat.tsx
package ui

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	cliutils "github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/cli/voice"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/version"
)

// TUIChatProps 是聊天界面的启动参数。
type TUIChatProps struct {
	RemoteURL         string
	RemoteToken       string
	InitialPrompt     string
	Resume            bool
	SessionID         string
	Fork              string
	MaxSteps          int
	AdditionalRules   []string
	AdditionalPrompts []string
	Columns           int
	Rows              int
	Verbose           bool
	Mode              string
	ModelName         string
	Directory         string
}

// tuiTranscriptLine 是对话区的一行及其可点击动作。
type tuiTranscriptLine struct {
	text     string
	clickKey string
}

// TUIChat 是聊天界面的状态模型。
type TUIChat struct {
	Props TUIChatProps

	ChatHistory          []core.ChatHistoryItem
	QueuedMessages       []string
	StreamingText        string
	StreamingReasoning   string
	IsWaitingForResponse bool
	ResponseStartTime    time.Time
	IsCompacting         bool
	CompactionStartTime  time.Time
	IsBashToolRunning    bool
	WasInterrupted       bool
	InputMode            bool
	ShowIntroMessage     bool
	StatusMessage        string
	DiffContent          string
	NavScreen            string
	IsRemoteMode         bool

	// 会话标签页与 Composer 面板（输入 / 待发送队列 / 内嵌终端）。
	SessionTabs   SessionTabsModel
	ComposerPanel composerPanel
	QueueSelected int
	Terminal      *TerminalPanel

	InputBuffer   string
	Mode          string
	SlashCommands []SlashCommandUIItem
	SlashSelected int
	HistoryIndex  int

	buf     *TextBuffer
	history *coreutils.InputHistory

	// 状态栏与全局折叠偏好。
	TotalCost          float64
	UnpricedRequests   int
	RunningJobs        int
	SessionSaveWarning string

	// 导航屏幕（ScreenRenderers 注入的视图模型）；为空时显示聊天界面。
	navModel navScreenModel

	// statusMessageAt 记录状态消息写入时间，用于 TTL 过期清理。
	statusMessageAt time.Time

	// Voice 是输入框的语音输入控制器；转写文本经 voiceResults 交回输入框。
	Voice        *VoiceController
	voiceResults chan string

	EditSelectorOpen  bool
	ExpandedTools     map[string]bool
	ExpandedReasoning map[string]bool

	// 等待回答的交互请求（优先级：问答 > 命令输入 > 权限确认，与 ChatScreenContent 一致）。
	ActivePermission   *PermissionRequestView
	ActiveQuiz         *QuizRequestView
	ActiveCommandInput *coreservices.CommandInputRequest
	modal              ChatModal
	modalKey           string

	OnSubmit             func(text string)
	OnInterrupt          func()
	OnPermissionResponse func(requestID string, approved bool, createPolicy, stopStream, forSession *bool)
	OnQuizAnswer         func(requestID, answer string, isCustomAnswer bool, answers []coreservices.QuizItemAnswer)
	OnCommandInputAnswer func(requestID, value string)
	OnCommandInputCancel func(requestID string)
	OnSessionSelect      func(sessionID string)
	OnTreeEntry          func(entryID, mode string)
	OnNewSessionTab      func()

	lastEscape   time.Time
	following    bool
	scrollTop    int
	now          func() time.Time
	lastRowMeta  []string // 每一行对应的可点击 key（渲染时记录）
	lastRendered bool
}

// NewTUIChat 创建聊天模型，默认从 auto 模式与欢迎语开始。
func NewTUIChat(props TUIChatProps) *TUIChat {
	if props.Columns <= 0 {
		props.Columns = 100
	}
	if props.Rows <= 0 {
		props.Rows = 30
	}
	mode := props.Mode
	if mode == "" {
		mode = "auto"
	}
	directory := props.Directory
	if directory == "" {
		if cwd, err := os.Getwd(); err == nil {
			directory = filepath.Base(cwd)
		}
	}
	modelName := props.ModelName
	if modelName == "" {
		modelName = "test:test"
	}
	chat := &TUIChat{
		Props:             props,
		Mode:              mode,
		IsRemoteMode:      props.RemoteURL != "",
		ShowIntroMessage:  props.RemoteURL == "",
		ExpandedTools:     map[string]bool{},
		ExpandedReasoning: map[string]bool{},
		following:         true,
		now:               time.Now,
		OnInterrupt:       func() {},
		SlashCommands:     defaultTUIChatCommands(props.RemoteURL == ""),
		voiceResults:      make(chan string, 4),
	}
	chat.Props.Directory = directory
	chat.Props.ModelName = modelName
	chat.SessionTabs = NewSessionTabs(props.SessionID, props.SessionID)
	chat.Terminal = &TerminalPanel{Cwd: directory}
	if !chat.IsRemoteMode {
		chat.Voice = newTUIChatVoice(chat.enqueueVoiceText)
	}
	return chat
}

func defaultTUIChatCommands(includeVoice bool) []SlashCommandUIItem {
	items := make([]SlashCommandUIItem, 0, 8)
	for _, descriptor := range builtinSlashCommands() {
		items = append(items, descriptor)
	}
	if includeVoice {
		items = append(items, SlashCommandUIItem{
			Name:        "voice",
			Description: "Voice input: record speech and insert the transcript (Ctrl+Q)",
			Category:    "system",
		})
	}
	return items
}

// enqueueVoiceText 由语音 goroutine 调用，只向通道投递，不直接改输入框状态。
func (c *TUIChat) enqueueVoiceText(text string) {
	if c.voiceResults == nil {
		return
	}
	select {
	case c.voiceResults <- text:
	default:
	}
}

// drainVoiceText 把已转写完成的文本追加到输入框（等待用户自己提交）。
func (c *TUIChat) drainVoiceText() {
	if c.voiceResults == nil {
		return
	}
	for {
		select {
		case text := <-c.voiceResults:
			if text != "" {
				c.inputBuffer().InsertText(text)
				c.syncInput()
			}
		default:
			return
		}
	}
}

// SetActiveModals 同步等待回答的请求并构建弹窗；请求换新时重建组件（清空选择状态）。
func (c *TUIChat) SetActiveModals(permission *PermissionRequestView, quiz *QuizRequestView, commandInput *coreservices.CommandInputRequest) {
	c.ActivePermission = permission
	c.ActiveQuiz = quiz
	c.ActiveCommandInput = commandInput
	key := ""
	switch {
	case quiz != nil:
		key = "quiz:" + quiz.RequestID
	case commandInput != nil:
		key = "cmd:" + commandInput.RequestID
	case permission != nil:
		key = "perm:" + permission.RequestID
	}
	if key == c.modalKey && (key == "" || c.modal != nil) {
		return
	}
	c.modalKey = key
	c.modal = nil
	switch {
	case quiz != nil && NewQuizModal != nil:
		c.modal = NewQuizModal(quiz, func(requestID, answer string, isCustomAnswer bool, answers []coreservices.QuizItemAnswer) {
			c.clearModal()
			if c.OnQuizAnswer != nil {
				c.OnQuizAnswer(requestID, answer, isCustomAnswer, answers)
			}
		}, nil)
	case commandInput != nil && NewCommandInputModal != nil:
		c.modal = NewCommandInputModal(*commandInput, func(requestID, value string) {
			c.clearModal()
			if c.OnCommandInputAnswer != nil {
				c.OnCommandInputAnswer(requestID, value)
			}
		}, func(requestID string) {
			c.clearModal()
			if c.OnCommandInputCancel != nil {
				c.OnCommandInputCancel(requestID)
			}
		})
	case permission != nil && NewPermissionModal != nil:
		c.modal = NewPermissionModal(permission, func(requestID string, approved bool, createPolicy, stopStream, forSession *bool) {
			c.clearModal()
			if c.OnPermissionResponse != nil {
				c.OnPermissionResponse(requestID, approved, createPolicy, stopStream, forSession)
			}
		})
	}
}

func (c *TUIChat) clearModal() {
	c.modal = nil
	c.modalKey = ""
	c.ActivePermission = nil
	c.ActiveQuiz = nil
	c.ActiveCommandInput = nil
}

func (c *TUIChat) modeLabel() string {
	switch c.Mode {
	case "default":
		return "Ask"
	case "plan":
		return "Plan"
	case "auto":
		return "Auto"
	case "bypassPermissions":
		return "Bypass"
	default:
		return c.Mode
	}
}

func (c *TUIChat) cycleMode() {
	order := []string{"default", "plan", "auto", "bypassPermissions"}
	index := 0
	for i, mode := range order {
		if mode == c.Mode {
			index = i
			break
		}
	}
	c.Mode = order[(index+1)%len(order)]
}

// visibleHistoryLines 展开对话历史：助手文本按 markdown 渲染，思考块与工具面板
// 按各自的全局折叠偏好显示，点击行可单独切换。
func (c *TUIChat) visibleHistoryLines() []tuiTranscriptLine {
	lines := make([]tuiTranscriptLine, 0, len(c.ChatHistory)*2)
	for index, item := range c.ChatHistory {
		if item.Hidden {
			continue
		}
		role := item.Message.Role
		content := messageContentString(item.Message.Content)
		reasoning := ""
		reasoningStreaming := false
		if item.Reasoning != nil {
			reasoning = item.Reasoning.Text
			reasoningStreaming = item.Reasoning.Active
		}
		if role == "assistant" && content != "" {
			extracted := cliutils.ExtractThinkingContent(content)
			if extracted.Thinking != "" && reasoning == "" {
				reasoning = extracted.Thinking
			}
			content = strings.TrimSpace(extracted.CleanedText)
		}
		if reasoning != "" {
			lines = append(lines, c.reasoningLines(itoa(index), reasoning, reasoningStreaming)...)
		}
		if len(item.ToolCallStates) > 0 {
			for toolIndex, state := range item.ToolCallStates {
				key := itoa(index) + ":" + itoa(toolIndex) + ":" + state.ToolCallID
				outputLines := toolOutputLines(state)
				name := state.ToolCall.Function.Name
				if name == "" {
					name = "tool"
				}
				lines = append(lines, tuiTranscriptLine{text: "⏺ " + name})
				if c.toolExpanded(key) {
					for _, outputLine := range outputLines {
						lines = append(lines, tuiTranscriptLine{text: outputLine})
					}
					lines = append(lines, tuiTranscriptLine{text: "click to collapse", clickKey: key})
				} else {
					remaining := maxInt(0, len(outputLines)-1)
					lines = append(lines, tuiTranscriptLine{text: "… " + itoa(remaining) + " earlier lines, click to expand", clickKey: key})
				}
			}
			continue
		}
		if content == "" {
			continue
		}
		rendered := content
		if role == "assistant" {
			rendered = RenderMarkdownString(content, nil)
		}
		parts := strings.Split(rendered, "\n")
		prefix := "⏺ "
		if role == "user" {
			prefix = "❯ "
		}
		for partIndex, part := range parts {
			text := part
			if partIndex == 0 {
				text = prefix + part
			}
			lines = append(lines, tuiTranscriptLine{text: text})
		}
	}
	if c.StreamingText != "" {
		for _, line := range strings.Split(RenderMarkdownString(c.StreamingText, nil), "\n") {
			lines = append(lines, tuiTranscriptLine{text: "⏺ " + line})
		}
	}
	if c.StreamingReasoning != "" {
		lines = append(lines, c.reasoningLines("streaming", c.StreamingReasoning, true)...)
	}
	if c.IsWaitingForResponse {
		lines = append(lines, tuiTranscriptLine{text: CurrentSymbols().Thinking + " " + i18n.T("action.thinking", nil)})
	}
	if c.EditSelectorOpen {
		lines = append(lines, tuiTranscriptLine{text: i18n.T("edit.none", nil)})
	}
	if len(lines) > 0 {
		// 末尾留一行空白，滚动一格时不会立刻把最新回答挤出视口（与 TS 的列表间距一致）。
		lines = append(lines, tuiTranscriptLine{text: ""})
	}
	return lines
}

// reasoningLines 渲染思考块：流式时展开，已结束块按全局偏好折叠，点击单独切换。
func (c *TUIChat) reasoningLines(key, text string, streaming bool) []tuiTranscriptLine {
	thought := strings.TrimRight(strings.ReplaceAll(text, "\r", ""), "\n")
	if strings.TrimSpace(thought) == "" {
		return nil
	}
	if !c.reasoningExpanded(key, streaming) {
		label := i18n.T("ui.reasoningFoldedHint", nil)
		if streaming {
			label = i18n.T("ui.reasoningFolded", nil)
		}
		return []tuiTranscriptLine{{text: label, clickKey: "reasoning:" + key}}
	}
	lines := make([]tuiTranscriptLine, 0, 4)
	for _, line := range strings.Split(thought, "\n") {
		if line == "" {
			line = " "
		}
		lines = append(lines, tuiTranscriptLine{text: line})
	}
	k := "reasoning:" + key
	lines = append(lines, tuiTranscriptLine{text: "click to collapse", clickKey: k})
	return lines
}

func (c *TUIChat) reasoningExpanded(key string, streaming bool) bool {
	if expanded, ok := c.ExpandedReasoning[key]; ok {
		return expanded
	}
	return streaming || IsReasoningExpanded()
}

func (c *TUIChat) toolExpanded(key string) bool {
	if expanded, ok := c.ExpandedTools[key]; ok {
		return expanded
	}
	return IsToolOutputExpanded()
}

func messageContentString(content any) string {
	switch typed := content.(type) {
	case string:
		return typed
	case []any:
		parts := make([]string, 0, len(typed))
		for _, part := range typed {
			if partMap, ok := part.(map[string]any); ok {
				if text, ok := partMap["text"].(string); ok {
					parts = append(parts, text)
				}
			}
		}
		return strings.Join(parts, "")
	default:
		return ""
	}
}

func toolOutputLines(state core.ToolCallState) []string {
	lines := make([]string, 0, 4)
	for _, output := range state.Output {
		if output.Content == "" {
			continue
		}
		lines = append(lines, strings.Split(output.Content, "\n")...)
	}
	if len(lines) == 0 {
		lines = append(lines, "(no output)")
	}
	return lines
}

func centerLine(text string, width int) string {
	length := len([]rune(text))
	padding := (width - length) / 2
	if padding < 0 {
		padding = 0
	}
	return strings.Repeat(" ", padding) + text
}

func (c *TUIChat) bannerLines() []string {
	logo := centerLine("███████", c.Props.Columns)
	versionLine := centerLine("TNT CLI v"+version.Version, c.Props.Columns)
	lines := []string{logo, versionLine}
	if c.IsRemoteMode {
		lines = append(lines, centerLine("◉ Remote Mode", c.Props.Columns))
	}
	return lines
}

func (c *TUIChat) introLines() []string {
	if !c.ShowIntroMessage {
		return nil
	}
	return []string{
		"",
		"TNT — AI-powered development assistant",
		"Type a message to start, or /help for commands.",
		"",
	}
}

func (c *TUIChat) statusLines() []string {
	lines := make([]string, 0, 2)
	if c.IsCompacting {
		lines = append(lines, i18n.T("action.compacting", nil))
	}
	if c.StatusMessage != "" {
		if !c.statusMessageAt.IsZero() {
			ttl := 3 * time.Second
			if len(c.StatusMessage) > 60 {
				ttl = 20 * time.Second
			}
			if now := c.now(); now.Sub(c.statusMessageAt) > ttl {
				c.StatusMessage = ""
				c.statusMessageAt = time.Time{}
			}
		}
		if c.StatusMessage != "" {
			lines = append(lines, c.StatusMessage)
		}
	}
	return lines
}

// SetStatusMessage 写入状态消息并开始 TTL 计时（短消息 3s，长消息 20s）。
func (c *TUIChat) SetStatusMessage(message string) {
	c.StatusMessage = message
	if message == "" {
		c.statusMessageAt = time.Time{}
		return
	}
	c.statusMessageAt = c.now()
}

func (c *TUIChat) composerLines() []string {
	if c.modal != nil {
		return strings.Split(c.modal.Render(), "\n")
	}
	rule := strings.Repeat("─", maxInt(10, c.Props.Columns))
	footer := c.statusBarText()
	lines := []string{c.composerTabBar()}
	switch c.ComposerPanel {
	case composerPanelQueue:
		lines = append(lines, rule)
		lines = append(lines, c.queuePanelLines()...)
		return append(lines, rule, footer)
	case composerPanelTerminal:
		lines = append(lines, rule)
		lines = append(lines, c.terminalPanelLines()...)
		return append(lines, rule, footer)
	}
	if c.Voice != nil && !c.IsRemoteMode {
		switch c.Voice.Phase() {
		case "recording":
			stopLabel := "Ctrl+Q"
			if c.Voice.StopKeyLabel != nil {
				stopLabel = c.Voice.StopKeyLabel()
			}
			lines = append(lines, i18n.T("composer.voiceRecording", map[string]any{
				"wave": voice.WaveformBars(c.Voice.Levels()),
				"time": voice.FormatVoiceElapsed(float64(c.Voice.ElapsedSeconds())),
				"key":  stopLabel,
			}))
		case "transcribing":
			lines = append(lines, i18n.T("composer.voiceTranscribing", nil))
		default:
			if errText := c.Voice.Error(); errText != "" {
				lines = append(lines, errText)
			}
		}
	}
	if len(c.QueuedMessages) > 0 {
		label := i18n.T("composer.queuedLabel", nil)
		for _, message := range c.QueuedMessages {
			lines = append(lines, label+" "+message)
		}
	}
	lines = append(lines, rule)
	lines = append(lines, c.inputLines(i18n.T("composer.placeholder", nil))...)
	lines = append(lines, rule, footer)
	return lines
}

// terminalPanelRows 是内嵌终端面板显示的行数。
const terminalPanelRows = 8

// queuePanelLines 渲染待发送队列：选中项用 › 标出。
func (c *TUIChat) queuePanelLines() []string {
	if len(c.QueuedMessages) == 0 {
		return []string{"(queue empty)"}
	}
	lines := make([]string, 0, len(c.QueuedMessages))
	for index, message := range c.QueuedMessages {
		pointer := "  "
		if index == c.QueueSelected {
			pointer = "› "
		}
		lines = append(lines, pointer+itoa(index+1)+" "+message)
	}
	return lines
}

// terminalPanelLines 渲染内嵌终端最近输出。
func (c *TUIChat) terminalPanelLines() []string {
	if c.Terminal == nil {
		return []string{"(terminal unavailable)"}
	}
	return c.Terminal.Lines(terminalPanelRows)
}

// cycleComposerPanel 在输入、待发送队列与内嵌终端面板间循环，切到终端时按需启动 shell。
func (c *TUIChat) cycleComposerPanel() {
	c.ComposerPanel = c.ComposerPanel.next()
	c.QueueSelected = 0
	if c.ComposerPanel == composerPanelTerminal {
		if c.Terminal == nil {
			c.Terminal = &TerminalPanel{Cwd: c.Props.Directory}
		}
		c.Terminal.open(uint16(maxInt(20, c.Props.Columns)), terminalPanelRows)
	}
}

// cycleSessionTab 切到下一个会话标签，并通知宿主切换会话。
func (c *TUIChat) cycleSessionTab() {
	tab, ok := c.SessionTabs.Next()
	if !ok || tab.ID == "" {
		return
	}
	if c.OnSessionSelect != nil {
		c.OnSessionSelect(tab.ID)
	}
}

// newSessionTab 新建一个未绑定会话的标签并激活它。
func (c *TUIChat) newSessionTab() {
	c.SessionTabs.Add(SessionTab{})
	if c.OnNewSessionTab != nil {
		c.OnNewSessionTab()
	}
}

// handleQueueKey 处理待发送队列面板按键：上下选择、回车放回输入框、Esc 返回。
func (c *TUIChat) handleQueueKey(input string, key lo18Key) {
	if key.Escape {
		c.ComposerPanel = composerPanelInput
		return
	}
	if key.UpArrow && c.QueueSelected > 0 {
		c.QueueSelected--
		return
	}
	if key.DownArrow && c.QueueSelected < len(c.QueuedMessages)-1 {
		c.QueueSelected++
		return
	}
	if key.Return && c.QueueSelected >= 0 && c.QueueSelected < len(c.QueuedMessages) {
		c.setInput(c.QueuedMessages[c.QueueSelected])
		c.ComposerPanel = composerPanelInput
	}
}

// handleTerminalKey 把按键转成 shell 输入序列；Esc 只收起面板，不结束进程。
func (c *TUIChat) handleTerminalKey(input string, key lo18Key) {
	if key.Escape {
		c.ComposerPanel = composerPanelInput
		return
	}
	if c.Terminal == nil {
		return
	}
	switch {
	case key.Return:
		c.Terminal.Write("\r")
	case key.Backspace:
		c.Terminal.Write("\x7f")
	case key.Tab:
		c.Terminal.Write("\t")
	case key.UpArrow:
		c.Terminal.Write("\x1b[A")
	case key.DownArrow:
		c.Terminal.Write("\x1b[B")
	case key.RightArrow:
		c.Terminal.Write("\x1b[C")
	case key.LeftArrow:
		c.Terminal.Write("\x1b[D")
	case key.Ctrl && input == "c":
		c.Terminal.Write("\x03")
	case !key.Ctrl && !key.Meta && input != "":
		c.Terminal.Write(input)
	}
}

// inputLines 渲染输入框：多行按行缩进，聚焦时在光标处显示块状光标。
func (c *TUIChat) inputLines(placeholder string) []string {
	text := c.InputBuffer
	cursor := len([]rune(text))
	showCursor := c.InputMode || c.InputBuffer == ""
	if text == "" {
		text = placeholder
		cursor = len([]rune(text))
	}
	runes := []rune(text)
	if showCursor {
		if cursor < 0 || cursor > len(runes) {
			cursor = len(runes)
		}
		runes = append(append(append([]rune{}, runes[:cursor]...), '▌'), runes[cursor:]...)
	}
	parts := strings.Split(string(runes), "\n")
	for index := range parts {
		if index == 0 {
			parts[index] = "> " + parts[index]
		} else {
			parts[index] = "  " + parts[index]
		}
	}
	return parts
}

// statusBarText 组装页脚状态栏：模式、目录、模型、思考深度，以及费用、
// 后台任务与保存警告；等待响应时追加中断提示。
func (c *TUIChat) statusBarText() string {
	parts := []string{c.modeLabel(), c.Props.Directory, c.Props.ModelName}
	if c.TotalCost > 0 || c.UnpricedRequests > 0 {
		amount := uiutils.FormatCostAmount(c.TotalCost)
		cost := i18n.T("status.cost", nil) + " " + amount
		if c.UnpricedRequests > 0 {
			cost += " (+" + itoa(c.UnpricedRequests) + " " + i18n.T("status.unpriced", nil) + ")"
		}
		parts = append(parts, cost)
	}
	if c.RunningJobs > 0 {
		parts = append(parts, i18n.T("action.background", nil)+": "+itoa(c.RunningJobs))
	}
	footer := strings.Join(parts, "  ")
	if c.SessionSaveWarning != "" {
		footer += "  " + c.SessionSaveWarning
	}
	if c.IsRemoteMode {
		footer += "  ◉ Remote"
	}
	if c.IsWaitingForResponse || c.IsCompacting {
		footer += "  " + i18n.T("composer.interruptHint", nil)
	}
	return footer
}

func (c *TUIChat) inputBuffer() *TextBuffer {
	if c.buf == nil {
		c.buf = NewTextBuffer(c.InputBuffer)
	}
	return c.buf
}

func (c *TUIChat) syncInput() {
	c.InputBuffer = c.inputBuffer().Text()
	c.SlashSelected = 0
}

func (c *TUIChat) setInput(text string) {
	c.inputBuffer().SetText(text)
	c.InputBuffer = text
	c.SlashSelected = 0
}

func (c *TUIChat) inputHistory() *coreutils.InputHistory {
	if c.history == nil {
		c.history = coreutils.NewInputHistory()
	}
	return c.history
}

// ClearInput 清空输入框（Ctrl+C 先清输入再退出）。
func (c *TUIChat) ClearInput() {
	c.setInput("")
	c.inputBuffer().SetCursor(0)
	if c.history != nil {
		c.history.ResetNavigation()
	}
}

// slashPaletteLines 返回输入框以 / 开头时的命令候选与导航提示。
func (c *TUIChat) slashPaletteLines() []string {
	if !strings.HasPrefix(c.InputBuffer, "/") || strings.Contains(c.InputBuffer, " ") {
		return nil
	}
	filtered := make([]SlashCommandUIItem, 0, len(c.SlashCommands))
	query := strings.ToLower(strings.TrimPrefix(c.InputBuffer, "/"))
	for _, command := range c.SlashCommands {
		if strings.Contains(strings.ToLower(command.Name), query) {
			filtered = append(filtered, command)
		}
	}
	if len(filtered) == 0 {
		return nil
	}
	lines := make([]string, 0, len(filtered))
	for index, command := range filtered {
		pointer := "  "
		if index == c.SlashSelected {
			pointer = "› "
		}
		lines = append(lines, pointer+"/"+command.Name+"  "+command.Description)
	}
	lines = append(lines, "↑/↓ to navigate · Tab to complete · Esc to close")
	return lines
}

func (c *TUIChat) transcriptCapacity() int {
	banner := len(c.bannerLines())
	intro := len(c.introLines())
	status := len(c.statusLines())
	composer := len(c.composerLines())
	extra := 0
	if c.InputBuffer != "" {
		extra += len(c.slashPaletteLines())
	}
	capacity := c.Props.Rows - banner - intro - status - composer - extra
	return maxInt(1, capacity)
}

// HandleKey 处理一次按键。
func (c *TUIChat) HandleKey(input string, key lo18Key) {
	c.drainVoiceText()
	if c.modal != nil {
		c.modal.HandleKey(input, key)
		return
	}
	if c.ActiveScreen() {
		if key.Escape {
			// 先交给屏幕（ProviderSetup 等需要清理后台请求），未自行关闭再兜底关闭。
			c.navModel.HandleKey(input, key)
			if c.ActiveScreen() {
				c.CloseScreen()
			}
			return
		}
		c.navModel.HandleKey(input, key)
		return
	}
	if key.Ctrl && input == "n" {
		c.cycleComposerPanel()
		return
	}
	if key.Ctrl && input == "t" {
		c.newSessionTab()
		return
	}
	if c.ComposerPanel == composerPanelTerminal {
		c.handleTerminalKey(input, key)
		return
	}
	if c.ComposerPanel == composerPanelQueue {
		c.handleQueueKey(input, key)
		return
	}
	if key.Escape {
		if c.Voice != nil && !c.IsRemoteMode && c.Voice.Cancel() {
			return
		}
		c.handleEscape()
		return
	}
	if c.Voice != nil && !c.IsRemoteMode && key.Ctrl && input == "q" {
		c.Voice.Toggle()
		return
	}
	if key.ShiftTab {
		c.cycleMode()
		return
	}
	if c.EditSelectorOpen {
		return
	}
	if key.Tab {
		if len(c.slashPaletteLines()) > 0 {
			c.completeSlashCommand()
			return
		}
		c.cycleSessionTab()
		return
	}
	if key.PageUp {
		c.pageUp()
		return
	}
	if key.PageDown {
		c.pageDown()
		return
	}
	if key.CtrlEnd {
		c.following = true
		c.scrollTop = 0
		return
	}
	if key.WheelUp {
		c.wheelUp()
		return
	}
	if key.Return {
		if key.Shift || key.Meta {
			c.inputBuffer().InsertText("\n")
			c.syncInput()
			return
		}
		c.submitInput()
		return
	}
	if key.LeftArrow {
		c.inputBuffer().MoveLeft()
		return
	}
	if key.RightArrow {
		c.inputBuffer().MoveRight()
		return
	}
	if key.Home {
		c.inputBuffer().MoveToStart()
		return
	}
	if key.End {
		c.inputBuffer().MoveToEnd()
		return
	}
	multiline := strings.Contains(c.InputBuffer, "\n")
	if key.UpArrow {
		if len(c.slashPaletteLines()) > 0 {
			if c.SlashSelected > 0 {
				c.SlashSelected--
			}
			return
		}
		if !multiline {
			if entry := c.inputHistory().NavigateUp(c.InputBuffer); entry != nil {
				c.setInput(*entry)
			}
		}
		return
	}
	if key.DownArrow {
		if len(c.slashPaletteLines()) > 0 {
			c.SlashSelected++
			return
		}
		if !multiline {
			if entry := c.inputHistory().NavigateDown(); entry != nil {
				c.setInput(*entry)
			} else {
				c.setInput("")
			}
		}
		return
	}
	if key.Backspace {
		c.inputBuffer().DeleteBackward()
		c.syncInput()
		return
	}
	if key.Delete {
		c.inputBuffer().DeleteForward()
		c.syncInput()
		return
	}
	if key.Ctrl && input == "u" {
		c.ClearInput()
		return
	}
	if key.Ctrl && input == "o" {
		ToggleReasoningExpanded()
		ToggleToolOutputExpanded()
		return
	}
	if !key.Ctrl && !key.Meta && input != "" {
		c.inputBuffer().InsertText(input)
		c.syncInput()
	}
}

func (c *TUIChat) handleEscape() {
	if c.IsWaitingForResponse || c.IsCompacting {
		if c.OnInterrupt != nil {
			c.OnInterrupt()
		}
		return
	}
	if c.EditSelectorOpen {
		c.EditSelectorOpen = false
		c.lastEscape = time.Time{}
		return
	}
	if len(c.slashPaletteLines()) > 0 {
		c.setInput("")
		return
	}
	now := c.now()
	if !c.lastEscape.IsZero() && now.Sub(c.lastEscape) <= 500*time.Millisecond {
		c.EditSelectorOpen = true
		c.lastEscape = time.Time{}
		return
	}
	c.lastEscape = now
}

func (c *TUIChat) completeSlashCommand() {
	if !strings.HasPrefix(c.InputBuffer, "/") || strings.Contains(c.InputBuffer, " ") {
		return
	}
	query := strings.ToLower(strings.TrimPrefix(c.InputBuffer, "/"))
	for _, command := range c.SlashCommands {
		if strings.HasPrefix(strings.ToLower(command.Name), query) {
			c.setInput("/" + command.Name + " ")
			return
		}
	}
}

func (c *TUIChat) submitInput() {
	text := strings.TrimSpace(c.InputBuffer)
	if text == "" {
		return
	}
	if text == "/voice" && c.Voice != nil && !c.IsRemoteMode {
		c.ClearInput()
		c.Voice.Toggle()
		return
	}
	c.inputHistory().AddEntry(text)
	c.ClearInput()
	c.EditSelectorOpen = false
	if c.OnSubmit != nil {
		c.OnSubmit(text)
	}
	// 记录用户消息，保持对话区稳定（真正的回合由宿主接管）。
	c.ChatHistory = append(c.ChatHistory, core.ChatHistoryItem{
		Message: core.ChatMessage{Role: "user", Content: text},
	})
}

func (c *TUIChat) pageUp() {
	lines := c.visibleHistoryLines()
	capacity := c.transcriptCapacity()
	start := c.effectiveStart(len(lines), capacity)
	c.following = false
	c.scrollTop = maxInt(0, start-(capacity-1))
}

func (c *TUIChat) pageDown() {
	lines := c.visibleHistoryLines()
	capacity := c.transcriptCapacity()
	maxStart := maxInt(0, len(lines)-capacity)
	c.following = false
	c.scrollTop = minInt(maxStart, c.scrollTop+(capacity-1))
}

func (c *TUIChat) wheelUp() {
	lines := c.visibleHistoryLines()
	capacity := c.transcriptCapacity()
	start := c.effectiveStart(len(lines), capacity)
	c.following = false
	c.scrollTop = maxInt(0, start-1)
}

func (c *TUIChat) effectiveStart(lineCount, capacity int) int {
	maxStart := maxInt(0, lineCount-capacity)
	if c.following {
		return maxStart
	}
	return clampInt(c.scrollTop, 0, maxStart)
}

// ClickRow 处理鼠标在屏幕第 row 行（1 起）的点击：展开/收起对应的工具面板。
func (c *TUIChat) ClickRow(row int) {
	if row < 1 || row > len(c.lastRowMeta) {
		return
	}
	key := c.lastRowMeta[row-1]
	if key == "" {
		return
	}
	if strings.HasPrefix(key, "reasoning:") {
		base := strings.TrimPrefix(key, "reasoning:")
		c.ExpandedReasoning[base] = !c.reasoningExpanded(base, base == "streaming")
		return
	}
	c.ExpandedTools[key] = !c.toolExpanded(key)
}

// View 渲染整个界面文本，并记录每行可点击区域。
func (c *TUIChat) View() string {
	c.drainVoiceText()
	if c.ActiveScreen() {
		c.lastRowMeta = nil
		c.lastRendered = true
		return c.navModel.Render()
	}
	banner := c.bannerLines()
	intro := c.introLines()
	status := c.statusLines()
	composer := c.composerLines()
	palette := []string(nil)
	if c.InputBuffer != "" {
		palette = c.slashPaletteLines()
	}

	transcript := c.visibleHistoryLines()
	capacity := c.transcriptCapacity()
	useViewport := getEnv("TNT_ALT_SCREEN") == "1"
	if !useViewport {
		capacity = maxInt(capacity, len(transcript))
	}
	start := c.effectiveStart(len(transcript), capacity)
	end := minInt(len(transcript), start+capacity)
	window := transcript[start:end]
	showJumpHint := !c.following && len(transcript) > capacity

	lines := make([]string, 0, len(banner)+len(intro)+len(window)+len(status)+len(palette)+len(composer)+1)
	meta := make([]string, 0, cap(lines))

	addLine := func(text, clickKey string) {
		lines = append(lines, text)
		meta = append(meta, clickKey)
	}
	for _, line := range banner {
		addLine(line, "")
	}
	for _, line := range intro {
		addLine(line, "")
	}
	// 未启用备用屏时，长对话从顶部开始展示；测试只关心窗口内包含最新内容。
	if !useViewport && len(transcript) > capacity {
		window = transcript[len(transcript)-capacity:]
	}
	for _, line := range window {
		addLine(line.text, line.clickKey)
	}
	if showJumpHint {
		addLine("Jump to latest message", "")
	}
	for _, line := range status {
		addLine(line, "")
	}
	for _, line := range palette {
		addLine(line, "")
	}
	for _, line := range composer {
		addLine(line, "")
	}
	c.lastRowMeta = meta
	c.lastRendered = true
	if c.SessionTabs.Visible() {
		lines = append([]string{c.SessionTabs.Render()}, lines...)
		meta = append([]string{""}, meta...)
		c.lastRowMeta = meta
	}
	return strings.Join(lines, "\n")
}

// InputHasFocus 报告输入区当前是否接受按键。
func (c *TUIChat) InputHasFocus() bool {
	return c.NavScreen == "" || c.NavScreen == "chat"
}

// ensure the compiler keeps sanitizeTerminalText shared helper referenced.
var _ = sanitizeTerminalText
