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

	"github.com/linanwanttodo/TNT/internal/cli/ui/selection"
	"github.com/linanwanttodo/TNT/internal/cli/ui/theme"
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
	SessionID         string
	Fork              string
	Mode              string
	ModelName         string
	Directory         string
	AdditionalRules   []string
	AdditionalPrompts []string
	MaxSteps          int
	Columns           int
	Rows              int
	Resume            bool
	Verbose           bool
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

	lastEscape   time.Time
	following    bool
	scrollTop    int
	now          func() time.Time
	lastRowMeta  []string // 每一行对应的可点击 key（渲染时记录）
	lastRendered bool

	// composer 选区与鼠标状态（点击定位光标、拖选、双击选词）。
	composerSelection      *selection.ComposerSelectionRange
	composerPress          *selection.VisualPoint
	composerDragging       bool
	composerLastClickAt    time.Time
	composerLastClickPoint selection.VisualPoint
	composerInputOffset    int // 输入行在 composerLines() 里的起始下标
	composerInputTopRow    int // 输入首行的屏幕行（0 起）
	composerInputLineCount int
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
// 用户消息只显示用户原文，harness 注入的 <system-reminder> 块不会进入界面。
func (c *TUIChat) visibleHistoryLines() []tuiTranscriptLine {
	th := tuiTheme()
	dotGlyph := CurrentSymbols().Bullet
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
		if role == "user" {
			if item.UserText != "" {
				content = item.UserText
			} else {
				content, _ = coreutils.SplitServedPrompt(content)
			}
			content = strings.TrimSpace(tuiStripReminders(content))
			if content == "" {
				continue
			}
			userLines := strings.Split(content, "\n")
			for partIndex, part := range userLines {
				text := tuiStyle(part, th.Text.Primary, false, false, false)
				if partIndex == 0 {
					text = tuiStyle("> ", th.Text.Subtle, false, false, false) + text
				} else {
					text = "  " + text
				}
				lines = append(lines, tuiTranscriptLine{text: text})
			}
			continue
		}
		if role == "system" {
			content = strings.TrimSpace(tuiStripReminders(content))
			if content == "" {
				continue
			}
			for _, part := range strings.Split(content, "\n") {
				lines = append(lines, tuiTranscriptLine{
					text: tuiStyle(dotGlyph+" ", th.Text.Secondary, false, false, false) + tuiStyle(part, th.Text.Primary, false, false, false),
				})
			}
			continue
		}
		if role == "assistant" && content != "" {
			extracted := cliutils.ExtractThinkingContent(content)
			if extracted.Thinking != "" && reasoning == "" {
				reasoning = extracted.Thinking
			}
			content = strings.TrimSpace(tuiStripReminders(extracted.CleanedText))
		}
		reasoning = tuiStripReminders(reasoning)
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
				lines = append(lines, tuiTranscriptLine{
					text: tuiStyle(dotGlyph+" ", th.Claude, false, false, false) + tuiStyle(name, th.Text.Primary, true, false, false),
				})
				if c.toolExpanded(key) {
					for _, outputLine := range outputLines {
						lines = append(lines, tuiTranscriptLine{
							text:     "  " + tuiStyle(tuiStripReminders(outputLine), th.Tool.Output, false, false, false),
							clickKey: key,
						})
					}
					lines = append(lines, tuiTranscriptLine{
						text:     tuiStyle("click to collapse", th.Tool.Hint, false, false, true),
						clickKey: key,
					})
				} else {
					remaining := maxInt(0, len(outputLines)-1)
					lines = append(lines, tuiTranscriptLine{
						text:     tuiStyle("… "+itoa(remaining)+" earlier lines, click to expand", th.Tool.Hint, false, false, true),
						clickKey: key,
					})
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
		for partIndex, part := range parts {
			text := part
			if partIndex == 0 {
				prefix := dotGlyph + " "
				prefixColor := th.Claude
				if role == "user" {
					prefixColor = th.User
				}
				text = tuiStyle(prefix, prefixColor, false, false, false) + part
			}
			lines = append(lines, tuiTranscriptLine{text: text})
		}
	}
	if c.StreamingText != "" {
		streamed := RenderMarkdownString(tuiStripReminders(c.StreamingText), nil)
		for partIndex, line := range strings.Split(streamed, "\n") {
			text := line
			if partIndex == 0 {
				text = tuiStyle(dotGlyph+" ", th.Claude, false, false, false) + line
			}
			lines = append(lines, tuiTranscriptLine{text: text})
		}
	}
	if c.StreamingReasoning != "" {
		lines = append(lines, c.reasoningLines("streaming", c.StreamingReasoning, true)...)
	}
	if c.EditSelectorOpen {
		lines = append(lines, tuiTranscriptLine{text: tuiStyle(i18n.T("edit.none", nil), th.Text.Secondary, false, true, false)})
	}
	if len(lines) > 0 {
		// 末尾留一行空白，滚动一格时不会立刻把最新回答挤出视口（与 TS 的列表间距一致）。
		lines = append(lines, tuiTranscriptLine{text: ""})
	}
	return lines
}

// reasoningLines 渲染思考块：流式时展开，已结束块按全局偏好折叠，点击单独切换。
func (c *TUIChat) reasoningLines(key, text string, streaming bool) []tuiTranscriptLine {
	th := tuiTheme()
	thought := strings.TrimRight(strings.ReplaceAll(text, "\r", ""), "\n")
	if strings.TrimSpace(thought) == "" {
		return nil
	}
	if !c.reasoningExpanded(key, streaming) {
		return []tuiTranscriptLine{{
			text:     tuiStyle(tuiFoldedReasoningLabel(streaming), th.Text.Secondary, false, true, false),
			clickKey: "reasoning:" + key,
		}}
	}
	lines := make([]tuiTranscriptLine, 0, 4)
	k := "reasoning:" + key
	for _, line := range strings.Split(thought, "\n") {
		if line == "" {
			line = " "
		}
		lines = append(lines, tuiTranscriptLine{
			text:     tuiStyle(line, th.Text.Secondary, false, true, false),
			clickKey: k,
		})
	}
	lines = append(lines, tuiTranscriptLine{
		text:     tuiStyle("click to collapse", th.Tool.Hint, false, false, true),
		clickKey: k,
	})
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

func (c *TUIChat) bannerParts() ([]string, int) {
	th := tuiTheme()
	lines := make([]string, 0, 6)
	// 终端太矮时省略字标，避免整屏被裁掉半截；列宽不足时退回两行紧凑字标。
	var logo []string
	if c.Props.Columns >= introWideLogoMinColumns && c.Props.Rows >= 14 {
		logo = introLogoRows
	} else if c.Props.Columns >= introCompactLogoMinColumns && c.Props.Rows >= 11 {
		logo = introCompactLogoRows
	}
	for _, row := range logo {
		lines = append(lines, tuiCenterStyled(row, th.Claude, c.Props.Columns, true))
	}
	lines = append(lines, tuiCenterStyled("TNT CLI v"+version.Version, th.Text.Secondary, c.Props.Columns, false))
	if c.IsRemoteMode {
		lines = append(lines, tuiCenterStyled("◉ Remote Mode", th.Accent, c.Props.Columns, true))
	}
	return lines, len(logo)
}

func (c *TUIChat) bannerLines() []string {
	lines, _ := c.bannerParts()
	return lines
}

func (c *TUIChat) introLines() []string {
	if !c.ShowIntroMessage {
		return nil
	}
	th := tuiTheme()
	return []string{
		"",
		tuiStyle("TNT — AI-powered development assistant", th.Text.Primary, true, false, false),
		tuiStyle("Type a message to start, or /help for commands.", th.Text.Secondary, false, false, false),
		"",
	}
}

func (c *TUIChat) statusLines() []string {
	th := tuiTheme()
	lines := make([]string, 0, 2)
	if c.IsCompacting {
		lines = append(lines, tuiStyle("  "+i18n.T("action.compacting", nil), th.Accent, false, false, false))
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
			lines = append(lines, tuiStyle("  "+c.StatusMessage, th.Status.Success, false, false, false))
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
	th := tuiTheme()
	if c.modal != nil {
		return strings.Split(c.modal.Render(), "\n")
	}
	footer := c.footerLine(th)
	focused := c.InputHasFocus()
	lines := make([]string, 0, 6)
	if c.Voice != nil && !c.IsRemoteMode {
		switch c.Voice.Phase() {
		case "recording":
			stopLabel := "Ctrl+Q"
			if c.Voice.StopKeyLabel != nil {
				stopLabel = c.Voice.StopKeyLabel()
			}
			lines = append(lines, tuiStyle("  "+i18n.T("composer.voiceRecording", map[string]any{
				"wave": voice.WaveformBars(c.Voice.Levels()),
				"time": voice.FormatVoiceElapsed(float64(c.Voice.ElapsedSeconds())),
				"key":  stopLabel,
			}), th.Text.Secondary, false, false, true))
		case "transcribing":
			lines = append(lines, tuiStyle("  "+i18n.T("composer.voiceTranscribing", nil), th.Text.Secondary, false, false, true))
		default:
			if errText := c.Voice.Error(); errText != "" {
				lines = append(lines, tuiStyle("  "+errText, th.Status.Error, false, false, false))
			}
		}
	}
	if len(c.QueuedMessages) > 0 {
		label := i18n.T("composer.queuedLabel", nil)
		for _, message := range c.QueuedMessages {
			lines = append(lines, tuiStyle("  "+label+" "+message, th.Text.Secondary, false, false, true))
		}
	}
	lines = append(lines, tuiComposerRule(th, c.Props.Columns, focused))
	c.composerInputOffset = len(lines)
	inputLines := c.inputLines()
	c.composerInputLineCount = len(inputLines)
	lines = append(lines, inputLines...)
	lines = append(lines, tuiComposerRule(th, c.Props.Columns, focused), footer)
	return lines
}

// inputLines 渲染输入框：幽灵占位文字用暗色，光标处用反显格。
func (c *TUIChat) inputLines() []string {
	th := tuiTheme()
	placeholder := i18n.T("composer.placeholder", nil)
	if c.IsRemoteMode {
		placeholder = i18n.T("composer.placeholderRemote", nil)
	}
	buf := c.inputBuffer()
	text := buf.Text()
	cursor := buf.Cursor()
	focused := c.InputHasFocus()
	marker := tuiStyle("> ", th.Text.Subtle, false, false, false)
	if text == "" {
		if focused {
			return []string{marker + tuiReverse(" ") + tuiPlaceholder(th, " "+placeholder)}
		}
		return []string{marker + tuiPlaceholder(th, placeholder)}
	}
	runes := []rune(text)
	if cursor < 0 {
		cursor = 0
	}
	if cursor > len(runes) {
		cursor = len(runes)
	}
	lineStart := 0
	lineIndex := 0
	for i := 0; i < cursor; i++ {
		if runes[i] == '\n' {
			lineStart = i + 1
			lineIndex++
		}
	}
	// 按行渲染整段文本，只在光标所在行插入反显格，并绘制鼠标选区高亮。
	rawLines := strings.Split(text, "\n")
	result := make([]string, 0, len(rawLines))
	cursorCol := cursor - lineStart
	selectionColors := selection.CurrentSelectionColors()
	for index, rawLine := range rawLines {
		prefix := "  "
		if index == 0 {
			prefix = marker
		}
		lineSelection := selection.SelectionOnVisualLine(c.composerSelection, index, rawLine)
		showCursor := index == lineIndex && focused
		result = append(result, prefix+tuiInputLineStyled(th, rawLine, cursorCol, showCursor, lineSelection, selectionColors))
	}
	if focused && lineIndex >= len(rawLines) {
		result = append(result, "  "+tuiReverse(" "))
	}
	return result
}

// footerLine 组装输入框下方的单行页脚：模式与目录在左，模型/费用/远程徽标在右。
func (c *TUIChat) footerLine(th theme.Theme) string {
	leftParts := []string{tuiStyle(c.modeLabel(), th.Accent, true, false, false)}
	if c.Props.Directory != "" {
		leftParts = append(leftParts, tuiStyle(c.Props.Directory, th.Text.Subtle, false, false, false))
	}
	rightParts := make([]string, 0, 5)
	if c.Props.ModelName != "" {
		rightParts = append(rightParts, tuiStyle(c.Props.ModelName, th.Text.Primary, false, false, false))
	} else {
		rightParts = append(rightParts, tuiStyle(i18n.T("status.noModel", nil), th.Status.Warning, false, false, false))
	}
	if c.TotalCost > 0 || c.UnpricedRequests > 0 {
		amount := uiutils.FormatCostAmount(c.TotalCost)
		cost := i18n.T("status.cost", nil) + " " + amount
		if c.UnpricedRequests > 0 {
			cost += " (+" + itoa(c.UnpricedRequests) + " " + i18n.T("status.unpriced", nil) + ")"
		}
		rightParts = append(rightParts, tuiStyle(cost, th.Text.Subtle, false, false, false))
	}
	if c.RunningJobs > 0 {
		rightParts = append(rightParts, tuiStyle(i18n.T("action.background", nil)+": "+itoa(c.RunningJobs), th.Text.Subtle, false, false, false))
	}
	if c.IsRemoteMode {
		rightParts = append(rightParts, tuiStyle("◉ Remote", th.Accent, false, false, false))
	}
	if c.IsWaitingForResponse || c.IsCompacting {
		rightParts = append(rightParts, tuiStyle(i18n.T("composer.interruptHint", nil), th.Text.Subtle, false, false, false))
	}
	if c.SessionSaveWarning != "" {
		rightParts = append(rightParts, tuiStyle(c.SessionSaveWarning, th.Status.Warning, false, false, false))
	}
	left := strings.Join(leftParts, "  ")
	right := strings.Join(rightParts, "  ")
	return " " + tuiPadBetween(left, right, maxInt(1, c.Props.Columns-1))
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
	c.composerSelection = nil
}

func (c *TUIChat) setInput(text string) {
	c.inputBuffer().SetText(text)
	c.InputBuffer = text
	c.SlashSelected = 0
	c.composerSelection = nil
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

func (c *TUIChat) slashPaletteMatches() []SlashCommandUIItem {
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
	return filtered
}

// slashPaletteLines 返回输入框以 / 开头时的命令候选与导航提示，最多显示 5 条并跟随选中项滚动。
func (c *TUIChat) slashPaletteLines() []string {
	filtered := c.slashPaletteMatches()
	if len(filtered) == 0 {
		return nil
	}
	selected := c.SlashSelected
	if selected > len(filtered)-1 {
		selected = len(filtered) - 1
	}
	if selected < 0 {
		selected = 0
	}
	first := selected - slashMaxVisibleCommands + 1
	if first > len(filtered)-slashMaxVisibleCommands {
		first = len(filtered) - slashMaxVisibleCommands
	}
	if first < 0 {
		first = 0
	}
	end := minInt(len(filtered), first+slashMaxVisibleCommands)
	lines := make([]string, 0, end-first+1)
	for index := first; index < end; index++ {
		pointer := "  "
		if index == selected {
			pointer = "› "
		}
		lines = append(lines, pointer+"/"+filtered[index].Name+"  "+filtered[index].Description)
	}
	lines = append(lines, "("+itoa(selected+1)+"/"+itoa(len(filtered))+")  ↑/↓ to navigate · Tab to complete · Esc to close")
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
	if c.hasComposerSelection() {
		if key.Escape {
			c.composerSelection = nil
			return
		}
		if key.Ctrl && key.Shift && input == "c" {
			c.copyComposerSelection()
			return
		}
		if key.Ctrl && key.Shift && input == "a" {
			c.selectAllComposer()
			return
		}
		if input != "" && !key.Ctrl && !key.Meta {
			c.composerSelection = nil
		}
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
		c.completeSlashCommand()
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
		if matches := c.slashPaletteMatches(); len(matches) > 0 {
			if c.SlashSelected < len(matches)-1 {
				c.SlashSelected++
			}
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

func (c *TUIChat) hasComposerSelection() bool {
	return c.composerSelection != nil && !selection.IsCollapsedSelection(*c.composerSelection)
}

func (c *TUIChat) composerTextLines() []string {
	return strings.Split(c.inputBuffer().Text(), "\n")
}

func (c *TUIChat) composerPointAt(row, col int) (selection.VisualPoint, string, bool) {
	lineIndex := row - c.composerInputTopRow
	if row < 0 || lineIndex < 0 || lineIndex >= c.composerInputLineCount {
		return selection.VisualPoint{}, "", false
	}
	lines := c.composerTextLines()
	line := ""
	if lineIndex < len(lines) {
		line = lines[lineIndex]
	}
	x := col - 2
	if x < 0 {
		x = 0
	}
	point := selection.VisualPoint{Row: lineIndex, Col: selection.VisualColFromX(line, x)}
	return selection.ClampVisualPoint(point, []string{line}), line, true
}

func (c *TUIChat) moveComposerCursorTo(point selection.VisualPoint) {
	lines := c.composerTextLines()
	offset := 0
	for index := 0; index < point.Row && index < len(lines); index++ {
		offset += len([]rune(lines[index])) + 1
	}
	offset += point.Col
	total := len([]rune(c.inputBuffer().Text()))
	if offset > total {
		offset = total
	}
	if offset < 0 {
		offset = 0
	}
	c.inputBuffer().SetCursor(offset)
	c.InputBuffer = c.inputBuffer().Text()
	c.SlashSelected = 0
}

// HandleComposerMouse 处理输入框上的鼠标按下、拖动与松开；坐标是屏幕 0 起行列。
func (c *TUIChat) HandleComposerMouse(row, col int, kind string) bool {
	if !c.InputHasFocus() {
		return false
	}
	point, line, ok := c.composerPointAt(row, col)
	if !ok {
		return false
	}
	switch kind {
	case "press":
		c.composerSelection = nil
		press := point
		c.composerPress = &press
		c.composerDragging = false
		now := c.now()
		doubleClick := !c.composerLastClickAt.IsZero() &&
			now.Sub(c.composerLastClickAt) <= 400*time.Millisecond &&
			c.composerLastClickPoint == point
		c.composerLastClickAt = now
		c.composerLastClickPoint = point
		if doubleClick {
			word := selection.WordRangeInLine(line, point.Col)
			if word.End > word.Start {
				c.composerSelection = &selection.ComposerSelectionRange{
					Anchor: selection.VisualPoint{Row: point.Row, Col: word.Start},
					Focus:  selection.VisualPoint{Row: point.Row, Col: word.End},
				}
				return true
			}
		}
		c.moveComposerCursorTo(point)
		return true
	case "drag":
		if c.composerPress == nil {
			return false
		}
		if !c.composerDragging && *c.composerPress == point {
			return true
		}
		c.composerDragging = true
		anchor := *c.composerPress
		c.composerSelection = &selection.ComposerSelectionRange{Anchor: anchor, Focus: point}
		return true
	case "release":
		if c.composerPress == nil {
			return false
		}
		dragged := c.composerDragging
		c.composerPress = nil
		c.composerDragging = false
		if dragged && os.Getenv("TNT_COPY_ON_SELECT") != "0" {
			c.copyComposerSelection()
		}
		return true
	}
	return false
}

func (c *TUIChat) selectedComposerText() string {
	if c.composerSelection == nil {
		return ""
	}
	lines := c.composerTextLines()
	mapping := make([][2]int, len(lines))
	for index := range lines {
		mapping[index] = [2]int{index, 0}
	}
	return selection.SelectedVisualText(c.composerSelection, lines, mapping)
}

func (c *TUIChat) copyComposerSelection() {
	selected := c.selectedComposerText()
	if selected == "" {
		c.SetStatusMessage(i18n.T("selection.copyEmpty", nil))
		c.composerSelection = nil
		return
	}
	lines := selection.CountCopiedLines(selected)
	c.composerSelection = nil
	outcome, err := cliutils.CopyText(selected, cliutils.CopyOptions{})
	if err != nil {
		c.SetStatusMessage(i18n.T("selection.copyFailed", nil))
		return
	}
	for _, channel := range outcome.Channels {
		if channel == cliutils.CopyChannelFile && outcome.File != "" {
			c.SetStatusMessage(i18n.T("selection.copyFile", map[string]any{"path": outcome.File}))
			return
		}
	}
	if lines == 1 {
		c.SetStatusMessage(i18n.T("selection.copiedLine", map[string]any{"count": lines}))
	} else {
		c.SetStatusMessage(i18n.T("selection.copiedLines", map[string]any{"count": lines}))
	}
}

func (c *TUIChat) selectAllComposer() {
	lines := c.composerTextLines()
	if len(lines) == 0 {
		return
	}
	last := len(lines) - 1
	c.composerSelection = &selection.ComposerSelectionRange{
		Anchor: selection.VisualPoint{Row: 0, Col: 0},
		Focus:  selection.VisualPoint{Row: last, Col: len([]rune(lines[last]))},
	}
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
	banner, logoRows := c.bannerParts()
	intro := c.introLines()
	status := c.statusLines()
	composer := c.composerLines()
	palette := []string(nil)
	if c.InputBuffer != "" {
		palette = c.slashPaletteLines()
	}
	if c.Props.Rows > 0 {
		// 内容放不下时整块省略字标（保留版本行），不把字标切成半截。
		for logoRows > 0 && len(banner)+len(intro)+len(status)+len(composer)+len(palette)+1 > c.Props.Rows {
			banner = banner[logoRows:]
			logoRows = 0
		}
	}

	transcript := c.visibleHistoryLines()
	capacity := c.Props.Rows - len(banner) - len(intro) - len(status) - len(composer) - len(palette)
	capacity = maxInt(1, capacity)
	useViewport := uiutils.AlternateScreenEnabled()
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
	for _, line := range window {
		addLine(line.text, line.clickKey)
	}
	if showJumpHint {
		th := tuiTheme()
		addLine(tuiStyle(i18n.T("ui.jumpToLatest", nil), th.Accent, false, false, false), "")
	}
	for _, line := range status {
		addLine(line, "")
	}
	for _, line := range palette {
		addLine(line, "")
	}
	composerTop := len(lines)
	for _, line := range composer {
		addLine(line, "")
	}
	c.composerInputTopRow = composerTop + c.composerInputOffset
	c.lastRowMeta = meta
	c.lastRendered = true
	return strings.Join(lines, "\n")
}

// InputHasFocus 报告输入区当前是否接受按键。
func (c *TUIChat) InputHasFocus() bool {
	return c.NavScreen == "" || c.NavScreen == "chat"
}

// ensure the compiler keeps sanitizeTerminalText shared helper referenced.
var _ = sanitizeTerminalText
