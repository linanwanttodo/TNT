// TUI 聊天主界面：横幅/欢迎语、对话记录视口、状态行与输入区。
// TS 版是 React 组件树（TUIChat + Composer + MainContent）；Go 版把这些
// 状态集中到一个模型里，渲染成等宽纯文本行，按键与滚轮/点击由 HandleKey 处理。
//
// 来源：extensions/cli/src/ui/TUIChat.tsx
package ui

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	clicache "github.com/linanwanttodo/TNT/internal/cli/cache"
	"github.com/linanwanttodo/TNT/internal/cli/services"
	clisession "github.com/linanwanttodo/TNT/internal/cli/session"
	"github.com/linanwanttodo/TNT/internal/cli/stream"
	keypkg "github.com/linanwanttodo/TNT/internal/cli/ui/key"
	"github.com/linanwanttodo/TNT/internal/cli/ui/screens"
	"github.com/linanwanttodo/TNT/internal/cli/ui/selection"
	"github.com/linanwanttodo/TNT/internal/cli/ui/theme"
	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/cli/ui/vim"
	cliutils "github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/cli/voice"
	"github.com/linanwanttodo/TNT/internal/core"
	corecontext "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/plugins"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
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
	// 本轮实时统计与结束后的汇总行（仅用于界面显示，不进入聊天历史）。
	StreamInputTokens  int
	StreamOutputTokens int
	StreamTokenRate    float64
	TurnSummary        string
	// turnSummaries 把每轮结束后的灰色统计行挂到对应助手消息（消息 id 或 idx:序号），只用于界面。
	turnSummaries       map[string]string
	turnStatsActive     bool
	turnStatsStart      time.Time
	turnStatsBaseIn     int
	turnStatsBaseOut    int
	turnStatsHistory    int
	IsCompacting        bool
	CompactionStartTime time.Time
	IsBashToolRunning   bool
	WasInterrupted      bool
	InputMode           bool
	ShowIntroMessage    bool
	StatusMessage       string
	DiffContent         string
	NavScreen           string
	IsRemoteMode        bool
	RemoteStatus        string

	InputBuffer      string
	Mode             string
	SlashCommands    []SlashCommandUIItem
	SlashSelected    int
	HistoryIndex     int
	historyNavActive bool

	showFileSearch    bool
	fileSearchFilter  string
	selectedFileIndex int
	// @ 建议：文件索引在菜单打开时取一次快照，候选按过滤词缓存。
	// shortcut: 索引在菜单打开期间完成刷新时要重开菜单才可见；索引变更事件化后在这里失效缓存。
	atSources    []SuggestionSource
	atAgents     []SuggestionSource
	atResources  []SuggestionSource
	atFilter     string
	atItems      []SuggestionItem
	atItemsValid bool

	// 输入框里 `skill:` 触发的技能上下文列表。
	showSkillSearch    bool
	skillSearchFilter  string
	selectedSkillIndex int
	skills             []coreutils.Skill
	skillsLoaded       bool
	pluginRefs         []PluginReference
	pluginRefsLoaded   bool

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
	Voice          *VoiceController
	voiceResults   chan string
	lastVoiceError string
	copyToast      string
	copyToastAt    time.Time

	EditSelectorOpen  bool
	ExpandedTools     map[string]bool
	ExpandedReasoning map[string]bool

	// 等待回答的交互请求（优先级：问答 > 命令输入 > 权限确认，与 ChatScreenContent 一致）。
	ActivePermission   *PermissionRequestView
	ActiveQuiz         *QuizRequestView
	ActiveCommandInput *coreservices.CommandInputRequest
	modal              ChatModal
	modalKey           string
	modalTop           int
	composerTop        int
	goalComposerRow    int
	todoComposerRow    int
	goalCollapsed      bool

	OnSubmit             func(text string)
	OnSubmitImages       func(text string, images map[string][]byte)
	OnFileAttached       func(filePath, content string)
	OnInterrupt          func()
	OnPermissionResponse func(requestID string, approved bool, createPolicy, stopStream, forSession *bool)
	OnQuizAnswer         func(requestID, answer string, isCustomAnswer bool, answers []coreservices.QuizItemAnswer)
	OnCommandInputAnswer func(requestID, value string)
	OnCommandInputCancel func(requestID string)
	OnSessionSelect      func(sessionID string)
	OnTreeEntry          func(entryID, mode string)
	OnExit               func()

	// KeyMatchers 与 KeyBindingConfig 来自用户键位配置；为空时用内置默认绑定。
	KeyMatchers      keypkg.KeyMatchers
	KeyBindingConfig keypkg.KeyBindingConfig
	exitRequested    bool

	spinner *LoadingAnimationModel

	// 历史搜索（Ctrl+F）状态。
	historySearchActive   bool
	historySearchQuery    string
	historySearchMatches  []string
	historySearchIndex    int
	historySearchOriginal string

	vimState      vim.VimState
	vimPersistent vim.VimPersistentState
	vimBuffer     *tuiVimBuffer
	vimActive     bool

	lastEscape time.Time
	following  bool
	scrollTop  int
	// bannerFrame 是启动页字标流光动画的当前帧；0 表示静态终帧。
	bannerFrame int
	// contextEstimateMode/Tokens 缓存首轮前系统提示词估算，模式不变时复用。
	contextEstimateMode     string
	contextEstimateFullMode bool
	contextEstimateTokens   int
	mouseCapture            bool
	screenDisabledMouse     bool
	pendingModelSelect      string
	now                     func() time.Time
	lastRowMeta             []string // 每一行对应的可点击 key（渲染时记录）
	lastRendered            bool

	// 对话记录的拖选选区（坐标是含横幅的内容行与码点列）。
	transcriptSelection  *selection.ComposerSelectionRange
	transcriptPress      *selection.VisualPoint
	transcriptDragging   bool
	transcriptClickAt    time.Time
	transcriptClickPoint selection.VisualPoint
	transcriptClickCount int      // 连续点击同一点：2 次选词、3 次选行
	transcriptPlain      []string // 上次渲染的内容纯文本行，供选区与复制使用
	transcriptPlainValid bool
	transcriptStart      int
	transcriptWindowTop  int
	transcriptWindowLen  int

	// transcriptCache 缓存对话区的虚拟条目；输入/历史/主题/折叠状态不变时直接复用。
	transcriptItems       []VirtualItem
	transcriptCacheHash   uint64
	transcriptCacheTheme  theme.Theme
	transcriptCacheLocale i18n.Locale
	transcriptItemsValid  bool
	// virtual 是 VirtualTranscript 的测量与高度缓存状态（跨帧复用）。
	virtual *VirtualTranscriptState

	// composer 选区与鼠标状态（点击定位光标、拖选、双击选词）。
	composerSelection      *selection.ComposerSelectionRange
	composerPress          *selection.VisualPoint
	composerDragging       bool
	composerLastClickAt    time.Time
	composerLastClickPoint selection.VisualPoint
	composerInputOffset    int // 输入行在 composerLines() 里的起始下标
	composerInputTopRow    int // 输入首行的屏幕行（0 起）
	composerInputLineCount int
	composerLayoutCache    *tuiComposerLayout
	composerScroll         int // 输入区可见窗口的首个视觉行
	// footerRow 是状态栏所在的屏幕行（0 起），footerThinkStart/End 是
	// 思考深度片段的列范围（0 起，闭区间）；未显示时为 -1。
	footerRow        int
	footerThinkStart int
	footerThinkEnd   int

	// 右键上下文菜单（ContextMenu 组件）与建议面板的行命中信息。
	contextMenu       *tuiContextMenuState
	paletteRowTop     int
	paletteRowCount   int
	paletteItemCount  int
	paletteTarget     string // "slash" | "file"
	paletteRowItems   []int  // 建议面板每行对应的候选下标（-1 表示非候选行）
	wheelLastAt       time.Time
	wheelLastDir      int
	wheelAverageGapMs float64
	wheelCarry        float64
}

// tuiContextMenuState 是一次打开的右键菜单。
type tuiContextMenuState struct {
	Row           int
	Col           int
	Target        selection.ContextMenuTarget
	SelectedIndex int
	Menu          *ContextMenu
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
		goalComposerRow:   -1,
		todoComposerRow:   -1,
		Mode:              mode,
		IsRemoteMode:      props.RemoteURL != "",
		ShowIntroMessage:  props.RemoteURL == "",
		ExpandedTools:     map[string]bool{},
		ExpandedReasoning: map[string]bool{},
		following:         true,
		mouseCapture:      os.Getenv("TNT_ENABLE_MOUSE") != "0",
		vimState:          vim.InitialVimState,
		now:               time.Now,
		OnInterrupt:       func() {},
		SlashCommands:     defaultTUIChatCommands(props.RemoteURL == ""),
		voiceResults:      make(chan string, 4),
		footerRow:         -1,
		footerThinkStart:  -1,
		footerThinkEnd:    -1,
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
	seen := map[string]bool{}
	for _, descriptor := range builtinSlashCommands() {
		seen[descriptor.Name] = true
		items = append(items, descriptor)
	}
	if includeVoice {
		items = append(items, SlashCommandUIItem{
			Name:           "voice",
			DescriptionKey: "cmd.voice",
			Category:       "system",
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

// visibleHistoryCount 是转录中可见的对话消息数，用作本地提示的锚点。
func (c *TUIChat) visibleHistoryCount() int {
	count := 0
	for _, item := range c.ChatHistory {
		if item.Hidden {
			continue
		}
		if item.Message.Role == "system" && strings.TrimSpace(messageContentString(item.Message.Content)) == "" {
			continue
		}
		count++
	}
	return count
}

// appendLocalNotice 把仅终端可见的提示写进消息流，不进会话历史也不进模型上下文。
func (c *TUIChat) appendLocalNotice(text string) {
	AppendSessionNotice(uiutils.SanitizeTerminalText(text), c.visibleHistoryCount())
}

// drainVoiceNotice 把语音控制的报错转成转录里的本地提示。
func (c *TUIChat) drainVoiceNotice() {
	if c.Voice == nil || c.IsRemoteMode {
		return
	}
	errText := c.Voice.Error()
	if errText == "" {
		c.lastVoiceError = ""
		return
	}
	if errText == c.lastVoiceError {
		return
	}
	c.lastVoiceError = errText
	c.appendLocalNotice(errText)
	if c.Voice.ClearError != nil {
		c.Voice.ClearError()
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

// spinnerFrame 返回加载动画的当前帧；计时器在每次轮询时推进。
func (c *TUIChat) spinnerFrame() string {
	if c.spinner == nil {
		c.spinner = NewLoadingAnimationModel(LoadingAnimationOptions{Color: tuiTheme().Claude})
	}
	frame := c.spinner.render()
	if frame == "" {
		return SpinnerFrames[0]
	}
	return frame
}

func (c *TUIChat) advanceSpinner() {
	if c.spinner == nil {
		c.spinner = NewLoadingAnimationModel(LoadingAnimationOptions{Color: tuiTheme().Claude})
	}
	_, _ = c.spinner.Update(loadingAnimationTickMsg{})
}

// advanceBannerFrame 推进启动页字标动画，一轮播完从头循环；未启动时返回 false。
func (c *TUIChat) advanceBannerFrame() bool {
	if c.bannerFrame <= 0 {
		return false
	}
	c.bannerFrame++
	if c.bannerFrame >= BrandAnimationFrames {
		c.bannerFrame = 1
	}
	return true
}

func (c *TUIChat) modeLabel() string { return modeLabel(c.Mode) }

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
// transcriptHash 对参与对话区渲染的状态做指纹，命中缓存时跳过整段 markdown 重排。
func (c *TUIChat) transcriptHash() uint64 {
	h := fnv.New64a()
	var buf [8]byte
	writeUint := func(v uint64) {
		binary.LittleEndian.PutUint64(buf[:], v)
		h.Write(buf[:])
	}
	writeStr := func(s string) {
		writeUint(uint64(len(s)))
		h.Write([]byte(s))
	}
	writeBool := func(b bool) {
		if b {
			h.Write([]byte{1})
		} else {
			h.Write([]byte{0})
		}
	}
	var writeAny func(v any)
	writeAny = func(v any) {
		switch typed := v.(type) {
		case nil:
			h.Write([]byte{0})
		case string:
			h.Write([]byte{1})
			writeStr(typed)
		case bool:
			h.Write([]byte{2})
			writeBool(typed)
		case float64:
			h.Write([]byte{3})
			writeUint(math.Float64bits(typed))
		case int:
			h.Write([]byte{4})
			writeUint(uint64(typed))
		case int64:
			h.Write([]byte{5})
			writeUint(uint64(typed))
		case map[string]any:
			h.Write([]byte{6})
			keys := make([]string, 0, len(typed))
			for key := range typed {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			writeUint(uint64(len(keys)))
			for _, key := range keys {
				writeStr(key)
				writeAny(typed[key])
			}
		case []any:
			h.Write([]byte{7})
			writeUint(uint64(len(typed)))
			for _, entry := range typed {
				writeAny(entry)
			}
		default:
			h.Write([]byte{8})
			writeStr(fmt.Sprintf("%v", typed))
		}
	}
	hashBoolMap := func(m map[string]bool) {
		keys := make([]string, 0, len(m))
		for key := range m {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		writeUint(uint64(len(keys)))
		for _, key := range keys {
			writeStr(key)
			writeBool(m[key])
		}
	}
	var writeToolState func(state core.ToolCallState)
	writeToolState = func(state core.ToolCallState) {
		writeStr(state.ToolCallID)
		writeStr(string(state.Status))
		writeStr(state.ToolCall.Function.Name)
		writeStr(state.ToolCall.Function.Arguments)
		writeAny(state.ParsedArgs)
		writeAny(map[string]any(state.ProcessedArgs))
		writeUint(uint64(len(state.Output)))
		for _, output := range state.Output {
			writeStr(output.Content)
			writeStr(output.Status)
		}
		writeStr(state.PermissionRequestID)
		writeStr(state.PermissionEscalationReason)
		writeUint(uint64(len(state.PermissionPreview)))
		for _, preview := range state.PermissionPreview {
			writeStr(preview.Type)
			writeStr(preview.Content)
		}
		writeUint(uint64(len(state.ChildToolCallStates)))
		for _, child := range state.ChildToolCallStates {
			writeToolState(child)
		}
	}
	writeStr(c.StreamingText)
	writeStr(c.StreamingReasoning)
	writeStr(c.TurnSummary)
	writeBool(c.EditSelectorOpen)
	writeBool(IsReasoningExpanded())
	writeBool(IsToolOutputExpanded())
	hashBoolMap(c.ExpandedTools)
	hashBoolMap(c.ExpandedReasoning)
	writeUint(uint64(len(c.ChatHistory)))
	for _, item := range c.ChatHistory {
		writeBool(item.Hidden)
		writeStr(item.Message.Role)
		writeStr(messageContentString(item.Message.Content))
		writeStr(item.UserText)
		if item.Reasoning != nil {
			writeBool(true)
			writeStr(item.Reasoning.Text)
			writeBool(item.Reasoning.Active)
		} else {
			writeBool(false)
		}
		writeUint(uint64(len(item.ToolCallStates)))
		for _, state := range item.ToolCallStates {
			writeToolState(state)
		}
	}
	summaryKeys := make([]string, 0, len(c.turnSummaries))
	for key := range c.turnSummaries {
		summaryKeys = append(summaryKeys, key)
	}
	sort.Strings(summaryKeys)
	writeUint(uint64(len(summaryKeys)))
	for _, key := range summaryKeys {
		writeStr(key)
		writeStr(c.turnSummaries[key])
	}
	for _, notice := range GetSessionNotices() {
		writeUint(uint64(notice.ID))
		writeStr(notice.Text)
		writeUint(uint64(notice.HistoryLength))
	}
	return h.Sum64()
}

// virtualItemFor 把带点击键的行包成一个虚拟条目（高度就是行数）。
func virtualItemFor(key string, lines []tuiTranscriptLine) VirtualItem {
	texts := make([]string, len(lines))
	keys := make([]string, len(lines))
	for index, line := range lines {
		texts[index] = line.text
		keys[index] = line.clickKey
	}
	estimate := len(lines)
	return VirtualItem{Key: key, Node: strings.Join(texts, "\n"), ClickKeys: keys, Estimate: &estimate}
}

// visibleHistoryLines 返回历史区（不含横幅与欢迎语）的扁平行。
func (c *TUIChat) visibleHistoryLines() []tuiTranscriptLine {
	lines := make([]tuiTranscriptLine, 0, len(c.ChatHistory)*3)
	for _, item := range c.historyItems() {
		for index, part := range strings.Split(item.Node, "\n") {
			key := ""
			if index < len(item.ClickKeys) {
				key = item.ClickKeys[index]
			}
			lines = append(lines, tuiTranscriptLine{text: part, clickKey: key})
		}
	}
	return lines
}

// historyItems 把历史消息、流式尾部与编辑提示拆成虚拟转录的条目。
// 每条消息由 MemoizedMessage 渲染；折叠覆盖按消息索引与工具分组键传入。
func (c *TUIChat) historyItems() []VirtualItem {
	th := tuiTheme()
	locale := i18n.GetLocale()
	hash := c.transcriptHash()
	if c.transcriptItemsValid && c.transcriptCacheHash == hash && c.transcriptCacheTheme == th && c.transcriptCacheLocale == locale {
		return c.transcriptItems
	}
	items := make([]VirtualItem, 0, len(c.ChatHistory)+len(GetSessionNotices())+3)
	type renderedHistory struct {
		index int
		lines []tuiTranscriptLine
		key   string
	}
	type visibleHistory struct {
		index int
		item  core.ChatHistoryItem
	}
	visible := make([]visibleHistory, 0, len(c.ChatHistory))
	for index, item := range c.ChatHistory {
		if item.Hidden {
			continue
		}
		if item.Message.Role == "system" && strings.TrimSpace(messageContentString(item.Message.Content)) == "" {
			continue
		}
		visible = append(visible, visibleHistory{index: index, item: item})
	}
	blocks := make([]coreutil.TranscriptBlock, 0, len(visible))
	pending := make([]int, 0)
	flushPending := func() {
		if len(pending) == 0 {
			return
		}
		toolCount := 0
		hasThinking := false
		var thinkingMs *int64
		var thinkingStartAt *int64
		for _, index := range pending {
			item := visible[index].item
			toolCount += len(item.ToolCallStates)
			if reasoning := item.Reasoning; reasoning != nil && strings.TrimSpace(reasoning.Text) != "" {
				hasThinking = true
				if reasoning.EndAt != nil && *reasoning.EndAt >= reasoning.StartAt {
					diff := *reasoning.EndAt - reasoning.StartAt
					if thinkingMs != nil {
						diff += *thinkingMs
					}
					thinkingMs = &diff
				}
				if reasoning.Active && reasoning.EndAt == nil && thinkingStartAt == nil {
					value := reasoning.StartAt
					thinkingStartAt = &value
				}
			}
		}
		if toolCount > 0 && len(pending) >= 2 {
			indexes := append([]int(nil), pending...)
			blocks = append(blocks, coreutil.TranscriptBlock{
				Type: "segment", Indexes: indexes, HasThinking: hasThinking,
				ThinkingMs: thinkingMs, ThinkingStartAt: thinkingStartAt, ToolCount: toolCount,
			})
		} else {
			for _, index := range pending {
				blocks = append(blocks, coreutil.TranscriptBlock{Type: "entry", Index: index})
			}
		}
		pending = pending[:0]
	}
	for i, entry := range visible {
		item := entry.item
		noText := strings.TrimSpace(messageContentString(item.Message.Content)) == ""
		hasTools := len(item.ToolCallStates) > 0
		hasThinking := item.Reasoning != nil && strings.TrimSpace(item.Reasoning.Text) != ""
		if item.Message.Role == "assistant" && noText && (hasTools || hasThinking) {
			pending = append(pending, i)
			continue
		}
		flushPending()
		blocks = append(blocks, coreutil.TranscriptBlock{Type: "entry", Index: i})
	}
	flushPending()
	rendered := make([]renderedHistory, 0, len(visible))
	for _, block := range blocks {
		if block.Type == "entry" {
			entry := visible[block.Index]
			props := MemoizedMessageProps{Item: entry.item, Index: entry.index, Width: c.Props.Columns}
			if expanded, ok := c.ExpandedReasoning[itoa(entry.index)]; ok {
				props.ReasoningExpanded = &expanded
			}
			if len(entry.item.ToolCallStates) > 0 {
				expanded := c.toolExpanded(memToolGroupKey(entry.index, entry.item.ToolCallStates))
				props.ToolsExpanded = &expanded
			}
			lines := props.RenderLines()
			if len(lines) == 0 {
				continue
			}
			if summary := c.turnSummaries[turnSummaryKey(entry.item, entry.index)]; summary != "" {
				lines = append(lines, tuiTranscriptLine{text: tuiStyle(summary, th.Text.Secondary, false, false, false)})
			}
			rendered = append(rendered, renderedHistory{index: entry.index, lines: lines, key: "h:" + itoa(entry.index)})
			continue
		}
		states := make([]core.ToolCallState, 0)
		thinkingParts := make([]string, 0)
		summary := ""
		firstIndex := 0
		for i, index := range block.Indexes {
			if index < 0 || index >= len(visible) {
				continue
			}
			entry := visible[index]
			if i == 0 {
				firstIndex = entry.index
			}
			states = append(states, entry.item.ToolCallStates...)
			if entry.item.Reasoning != nil && strings.TrimSpace(entry.item.Reasoning.Text) != "" {
				thinkingParts = append(thinkingParts, entry.item.Reasoning.Text)
			}
			if text := c.turnSummaries[turnSummaryKey(entry.item, entry.index)]; text != "" {
				summary = text
			}
		}
		if len(states) == 0 {
			continue
		}
		thinking := &ToolThinking{
			Text:            strings.Join(thinkingParts, "\n\n"),
			HasThinking:     block.HasThinking,
			ThinkingActive:  block.ThinkingStartAt != nil,
			ThinkingStartAt: block.ThinkingStartAt,
			ThinkingMs:      block.ThinkingMs,
		}
		toolKey := memToolGroupKey(firstIndex, states)
		expanded := c.toolExpanded(toolKey)
		groupLines := strings.Split(renderToolGroupDisplay(states, thinking, &expanded, c.Props.Columns), "\n")
		lines := make([]tuiTranscriptLine, 0, len(groupLines)+1)
		for _, line := range groupLines {
			lines = append(lines, tuiTranscriptLine{text: line, clickKey: toolKey})
		}
		if summary != "" {
			lines = append(lines, tuiTranscriptLine{text: tuiStyle(summary, th.Text.Secondary, false, false, false)})
		}
		rendered = append(rendered, renderedHistory{index: firstIndex, lines: lines, key: "tool-segment-" + itoa(firstIndex)})
	}
	visibleCount := len(visible)
	buckets := NoticesByHistoryIndex(GetSessionNotices(), visibleCount)
	appendNotices := func(anchor int) {
		for _, notice := range buckets[anchor] {
			lines := make([]tuiTranscriptLine, 0, 2)
			for _, part := range strings.Split(uiutils.SanitizeTerminalText(notice.Text), "\n") {
				lines = append(lines, tuiTranscriptLine{text: tuiStyle(part, th.Text.Secondary, false, false, false)})
			}
			items = append(items, virtualItemFor("notice:"+itoa(notice.ID), lines))
		}
	}
	appendNotices(0)
	for visibleIndex, entry := range rendered {
		items = append(items, virtualItemFor(entry.key, entry.lines))
		appendNotices(visibleIndex + 1)
	}
	if c.StreamingReasoning != "" {
		if lines := c.reasoningLines("streaming", c.StreamingReasoning, true); len(lines) > 0 {
			items = append(items, virtualItemFor("streaming-reasoning", lines))
		}
	}
	if c.StreamingText != "" {
		live := core.ChatHistoryItem{
			Message: core.ChatMessage{
				Role:     "assistant",
				Content:  c.StreamingText,
				Metadata: map[string]any{"isStreaming": true},
			},
		}
		streamProps := MemoizedMessageProps{Item: live, Index: len(c.ChatHistory), Width: c.Props.Columns}
		if lines := streamProps.RenderLines(); len(lines) > 0 {
			items = append(items, virtualItemFor("streaming", lines))
		}
	}
	if c.EditSelectorOpen {
		items = append(items, virtualItemFor("edit-selector", []tuiTranscriptLine{{
			text: tuiStyle(i18n.T("edit.none", nil), th.Text.Secondary, false, true, false),
		}}))
	}
	c.transcriptItems = items
	c.transcriptCacheHash = hash
	c.transcriptCacheTheme = th
	c.transcriptCacheLocale = locale
	c.transcriptItemsValid = true
	c.transcriptPlainValid = false
	return items
}

// reasoningLines 用思考块组件渲染思考文本：流式展开、已结束按偏好折叠，点击切换。
func (c *TUIChat) reasoningLines(key, text string, streaming bool) []tuiTranscriptLine {
	th := tuiTheme()
	thought := strings.TrimRight(strings.ReplaceAll(text, "\r", ""), "\n")
	if strings.TrimSpace(thought) == "" {
		return nil
	}
	message := NewThinkingMessage(ThinkingMessageProps{Thought: thought, IsStreaming: streaming})
	if expanded, ok := c.ExpandedReasoning[key]; ok {
		message.Override = &expanded
	}
	rendered := message.Render()
	if len(rendered) == 0 {
		return nil
	}
	lines := make([]tuiTranscriptLine, 0, len(rendered))
	k := "reasoning:" + key
	for _, line := range rendered {
		color := th.Text.Secondary
		italic := true
		if strings.TrimSpace(line) == "" {
			line = " "
		}
		lines = append(lines, tuiTranscriptLine{
			text:     tuiStyle(line, color, false, italic, false),
			clickKey: k,
		})
	}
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
		lines = append(lines, i18n.T("ui.noOutput", nil))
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

// modelStatus 把当前模型信息转成状态栏与横幅需要的结构。
func (c *TUIChat) modelStatus() *ModelStatus {
	status := &ModelStatus{Name: c.Props.ModelName}
	if services.Services.Model != nil {
		if state := services.Services.Model.GetState(); state.Model != nil {
			// 切换模型后立即读取当前模型名，而不是启动参数里的旧名字。
			if name := state.Model.Name; name != "" {
				status.Name = name
			} else if state.Model.Model != "" {
				status.Name = state.Model.Model
			}
			if options := state.Model.DefaultCompletionOptions; options != nil {
				status.DefaultCompletionOptions = &ModelThinkingOptions{
					Reasoning:       options.Reasoning,
					ReasoningEffort: options.ReasoningEffort,
				}
			}
		}
	}
	if status.Name == "" {
		return nil
	}
	return status
}

// bannerParts 渲染启动页品牌横幅（Logo + 版本 + 模型·思考深度 + 帮助提示），
// 终端过矮时省略字标，列宽较窄时退回两行紧凑字标。
func (c *TUIChat) bannerParts() ([]string, int) {
	columns := c.Props.Columns
	banner := RenderBrandBanner(BrandBannerProps{Version: version.Version, Columns: columns, Model: c.modelStatus(), Frame: c.bannerFrame})
	lines := strings.Split(banner, "\n")
	logoRows := brandLogoRowCount(columns)
	// 字标块由 logo 行 + 一个空行组成。
	if logoRows > 0 && len(lines) >= logoRows {
		if c.Props.Rows < 14 {
			drop := logoRows
			if len(lines) > drop && strings.TrimSpace(lines[drop]) == "" {
				drop++
			}
			lines = lines[drop:]
			logoRows = 0
		}
	}
	if c.IsRemoteMode {
		lines = append(lines, tuiCenterStyled(RenderRemoteModeBadge(true), tuiTheme().Accent, columns, true))
	}
	return lines, logoRows
}

func (c *TUIChat) bannerLines() []string {
	lines, _ := c.bannerParts()
	return lines
}

// transcriptContentLines 构建可滚动内容：启动横幅与欢迎语在最前，随后是对话历史，
// 因此消息变多后横幅会随内容一起滚出屏幕，而不是固定在顶部。
func (c *TUIChat) transcriptContentItems() []VirtualItem {
	banner, logoRows := c.bannerParts()
	intro := c.introLines()
	if c.Props.Rows > 0 && len(banner)+len(intro) > 0 {
		chrome := len(c.statusLines()) + len(c.composerLines())
		if c.InputBuffer != "" {
			chrome += len(c.slashPaletteLines())
		}
		// 内容放不下时整块省略字标（保留版本行），不把字标切成半截；字标被顶出后停止动画。
		for logoRows > 0 && len(banner)+len(intro)+chrome+1 > c.Props.Rows {
			banner = banner[logoRows:]
			logoRows = 0
			c.bannerFrame = 0
		}
	}
	history := c.historyItems()
	items := make([]VirtualItem, 0, len(history)+1)
	if len(banner)+len(intro) > 0 {
		lines := make([]tuiTranscriptLine, 0, len(banner)+len(intro))
		for _, line := range banner {
			lines = append(lines, tuiTranscriptLine{text: line})
		}
		for _, line := range intro {
			lines = append(lines, tuiTranscriptLine{text: line})
		}
		items = append(items, virtualItemFor("chrome", lines))
	}
	items = append(items, history...)
	return items
}

func (c *TUIChat) transcriptContentLines() []tuiTranscriptLine {
	items := c.transcriptContentItems()
	lines := make([]tuiTranscriptLine, 0, len(c.ChatHistory)*3)
	for _, item := range items {
		for index, part := range strings.Split(item.Node, "\n") {
			key := ""
			if index < len(item.ClickKeys) {
				key = item.ClickKeys[index]
			}
			lines = append(lines, tuiTranscriptLine{text: part, clickKey: key})
		}
	}
	return lines
}

func (c *TUIChat) introLines() []string {
	if !c.ShowIntroMessage {
		return nil
	}
	return []string{""}
}

func (c *TUIChat) statusLines() []string {
	th := tuiTheme()
	lines := make([]string, 0, 3)
	cancelHint := i18n.T("composer.interruptHint", nil)
	nowMs := c.now().UnixMilli()
	if c.IsWaitingForResponse {
		start := c.ResponseStartTime.UnixMilli()
		if c.ResponseStartTime.IsZero() {
			start = nowMs
		}
		status := RenderActionStatus(ActionStatusProps{
			Message:      i18n.T("action.thinking", nil),
			Visible:      true,
			ShowSpinner:  true,
			SpinnerFrame: c.spinnerFrame(),
			CancelHint:   cancelHint,
			StartTime:    start,
			Columns:      c.Props.Columns,
			LoadingColor: "gray",
			TokenSummary: FormatTokenArrows(c.StreamInputTokens, c.StreamOutputTokens),
			TokenRate:    c.StreamTokenRate,
		}, nowMs)
		if status != "" {
			lines = append(lines, status)
		}
	}
	if c.IsCompacting {
		start := c.CompactionStartTime.UnixMilli()
		if c.CompactionStartTime.IsZero() {
			start = nowMs
		}
		status := RenderActionStatus(ActionStatusProps{
			Message:      i18n.T("action.compacting", nil),
			Visible:      true,
			ShowSpinner:  true,
			SpinnerFrame: c.spinnerFrame(),
			CancelHint:   cancelHint,
			StartTime:    start,
			Columns:      c.Props.Columns,
			LoadingColor: "grey",
		}, nowMs)
		if status != "" {
			lines = append(lines, status)
		}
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
			lines = append(lines, tuiStyle("  "+c.StatusMessage, th.Accent, false, false, false))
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
		}
	}
	if len(c.QueuedMessages) > 0 {
		queued := make([]stream.QueuedMessage, 0, len(c.QueuedMessages))
		for index, message := range c.QueuedMessages {
			queued = append(queued, stream.QueuedMessage{ID: itoa(index), Message: message})
		}
		for _, line := range strings.Split(RenderQueuedMessages(QueuedMessagesProps{Messages: queued}), "\n") {
			lines = append(lines, line)
		}
	}
	if c.historySearchActive {
		current := 0
		if len(c.historySearchMatches) > 0 {
			current = c.historySearchIndex + 1
		}
		hint := i18n.T("composer.historySearchHint", map[string]any{
			"query":   c.historySearchQuery,
			"current": current,
			"total":   len(c.historySearchMatches),
		})
		lines = append(lines, tuiStyle("  "+hint, th.Text.Secondary, false, false, true))
	}
	if c.historyNavActive {
		if index, total, active := c.inputHistory().NavigationPosition(); active && total > 0 {
			header := i18n.T("composer.historyPosition", map[string]any{
				"current": index + 1,
				"total":   total,
			})
			lines = append(lines, tuiStyle(header, th.Accent, false, false, false))
		}
	}
	c.goalComposerRow = -1
	if goal := session.GetSessionGoal(); strings.TrimSpace(goal) != "" {
		if c.goalCollapsed {
			c.goalComposerRow = len(lines)
			lines = append(lines, "  "+compStyle(i18n.T("goals.badge", nil)+" >", th.Accent, "", true, false, false, false, false))
		} else {
			c.goalComposerRow = len(lines)
			lines = append(lines, "  "+RenderGoalIndicator(goal)+" "+compStyle("v", th.Accent, "", false, false, false, false, false))
		}
	}
	c.todoComposerRow = -1
	if todos, _ := tools.ReadTodoState(c.ChatHistory); len(todos) > 0 {
		if todoLines := RenderTodoIndicator(TodoIndicatorProps{Todos: todos}); len(todoLines) > 0 {
			c.todoComposerRow = len(lines)
			for _, line := range todoLines {
				lines = append(lines, "  "+line)
			}
		}
	}
	inputLines := c.inputLines()
	c.composerInputLineCount = len(inputLines)
	lines = append(lines, c.composerInputRule(th, true, focused))
	c.composerInputOffset = len(lines)
	lines = append(lines, inputLines...)
	if c.showSkillSearch {
		lines = append(lines, c.skillSuggestionLines()...)
	}
	lines = append(lines, c.composerInputRule(th, false, focused), footer)
	return lines
}

// inputLines 渲染输入框：按显示宽度折行，幽灵占位文字用暗色，光标处用反显格。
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
	layout := c.composerLayout()
	rows := layout.rows
	logicalRow, logicalCol := layout.cursorLogical(cursor)
	cursorVisual, cursorCol := layout.cursorRow(logicalRow, logicalCol)
	first, last := c.composerVisibleWindow(len(rows), cursorVisual)
	selectionColors := selection.CurrentSelectionColors()
	result := make([]string, 0, last-first)
	for index := first; index < last; index++ {
		line := rows[index]
		prefix := "  "
		if index == 0 {
			prefix = marker
		}
		lineSelection := selection.SelectionOnVisualLine(c.composerSelection, index, line.text)
		showCursor := index == cursorVisual && focused
		result = append(result, prefix+tuiInputLineStyled(th, line.text, cursorCol, showCursor, lineSelection, selectionColors))
	}
	return result
}

// footerLine 用状态栏组件渲染输入框下方的单行页脚。
func (c *TUIChat) footerLine(th theme.Theme) string {
	sessionStatus := "idle"
	if c.IsWaitingForResponse || c.IsCompacting {
		sessionStatus = "running"
	}
	jobs := make([]struct{ Kind string }, 0, c.RunningJobs)
	for i := 0; i < c.RunningJobs; i++ {
		jobs = append(jobs, struct{ Kind string }{Kind: "shell"})
	}
	var onOpenJobs func()
	if c.RunningJobs > 0 {
		onOpenJobs = func() { c.OpenScreen("jobs") }
	}
	mode := c.modeLabel()
	modeColor := th.Accent
	if session.GetSessionFullMode() {
		mode = "Full-" + mode
		modeColor = th.Status.Error
	}
	vimLabel := ""
	if clisession.IsVimEnabled() {
		if c.vimState.Mode == vim.VimModeNormal {
			vimLabel = " " + tuiStyle(i18n.T("ui.vimNormalMode", nil), th.Accent, true, false, false)
		} else {
			vimLabel = " " + tuiStyle(i18n.T("ui.vimInsertMode", nil), th.Text.Secondary, false, false, false)
		}
	}
	barColumns := c.Props.Columns - compRunewidth(stripANSIForWidth(mode)) - 1 - compRunewidth(stripANSIForWidth(vimLabel))
	if barColumns < 20 {
		barColumns = 20
	}
	totalCost := c.TotalCost
	contextUsage := c.contextUsage()
	bar := &BottomStatusBar{Props: BottomStatusBarProps{
		RemoteURL:          c.Props.RemoteURL,
		IsRemoteMode:       c.IsRemoteMode,
		Model:              c.modelStatus(),
		Columns:            barColumns,
		SessionStatus:      sessionStatus,
		OnOpenJobs:         onOpenJobs,
		RunningJobs:        jobs,
		TotalCost:          &totalCost,
		UnpricedRequests:   c.UnpricedRequests,
		SessionSaveWarning: c.SessionSaveWarning,
		RemoteStatus:       c.RemoteStatus,
		ContextTokens:      contextUsage.Tokens,
		ContextWindow:      contextUsage.ContextWindow,
		ContextPercent:     contextUsage.Percent,
		CacheHitRate:       clicache.SessionCacheHitRate(),
	}}
	rendered := " " + tuiStyle(mode, modeColor, true, false, false) + vimLabel + bar.Render()
	c.footerThinkStart, c.footerThinkEnd = -1, -1
	if bar.ThinkStart >= 0 {
		prefix := compRunewidth(" "+mode) + compRunewidth(stripANSIForWidth(vimLabel))
		c.footerThinkStart = prefix + bar.ThinkStart
		c.footerThinkEnd = prefix + bar.ThinkEnd
	}
	return rendered
}

// stripANSIForWidth 去掉着色码，只留纯文本用于列宽计算。
func stripANSIForWidth(text string) string {
	var out strings.Builder
	inEscape := false
	for _, r := range text {
		if r == 0x1b {
			inEscape = true
			continue
		}
		if inEscape {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				inEscape = false
			}
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}

// handleVimKey 在 vim 模式下把按键交给 vim 状态机并执行缓冲区动作。
func (c *TUIChat) handleVimKey(input string, key lo18Key) bool {
	if !clisession.IsVimEnabled() {
		c.vimActive = false
		return false
	}
	if !c.vimActive {
		c.vimActive = true
		c.vimState = vim.InitialVimState
		c.vimPersistent = vim.InitialVimPersistentState
	}
	if c.EditSelectorOpen {
		return false
	}
	if key.Escape {
		if c.IsWaitingForResponse || c.IsCompacting {
			return false
		}
		if len(c.slashPaletteLines()) > 0 || strings.HasPrefix(strings.TrimSpace(c.InputBuffer), "!") {
			return false
		}
	}
	run := func(vimKey vim.VimKey) vim.VimTransitionResult {
		result := vim.TransitionVim(c.vimState, c.vimPersistent, vimKey)
		c.vimState = result.State
		c.vimPersistent = result.Persistent
		if len(result.Commands) > 0 && c.vimBuffer != nil {
			vim.ApplyVimCommands(c.vimBuffer, result.Commands)
			c.syncInput()
		}
		return result
	}
	// 终端可能把连续按键合并成一段文本送达；普通模式下逐个字符过状态机。
	if c.vimState.Mode == vim.VimModeNormal && !key.Ctrl && !key.Meta && len([]rune(input)) > 1 {
		if strings.ContainsAny(input, "\n\r") {
			// 带换行的块是粘贴：转回插入模式整段写入，不把字符当命令执行。
			run(vim.VimKey{Name: "i", Sequence: "i", Insertable: true})
			c.inputBuffer().InsertText(input)
			c.syncInput()
			return true
		}
		runes := []rune(input)
		for index := 0; index < len(runes); index++ {
			if c.vimState.Mode != vim.VimModeNormal {
				c.inputBuffer().InsertText(string(runes[index:]))
				c.syncInput()
				return true
			}
			result := run(vim.VimKey{Name: string(runes[index]), Sequence: string(runes[index]), Insertable: true})
			if !result.Handled && c.vimState.Mode == vim.VimModeInsert {
				c.inputBuffer().InsertText(string(runes[index:]))
				c.syncInput()
				return true
			}
		}
		return true
	}
	vimKey := vim.VimKey{
		Name:       c.keyObject(input, key).Name,
		Sequence:   input,
		Ctrl:       key.Ctrl,
		Alt:        key.Meta,
		Shift:      key.Shift,
		Insertable: !key.Ctrl && !key.Meta && input != "",
	}
	return run(vimKey).Handled
}

// contextUsage 返回上下文占用：优先最近一次请求的实测值，首轮前用系统提示词估算。
func (c *TUIChat) contextUsage() uiutils.ContextUsage {
	model := services.Services.Model.GetState().Model
	if model == nil || model.ContextLength == nil || *model.ContextLength <= 0 {
		return uiutils.ContextUsage{}
	}
	// 上下文占用取最近一次请求的 prompt token 数，不是会话累计用量（累计会随每轮请求翻倍膨胀）。
	measured := 0
	if id := session.GetCurrentSessionID(); id != "" {
		if snapshot := corecontext.GetContextUsage(&id); snapshot != nil {
			if snapshot.MeasuredPromptTokens != nil && *snapshot.MeasuredPromptTokens > 0 {
				measured = *snapshot.MeasuredPromptTokens
			} else if snapshot.Used > 0 {
				measured = snapshot.Used
			}
		}
	}
	if measured <= 0 {
		measured = c.estimatedContextTokens()
	}
	if measured <= 0 {
		return uiutils.ContextUsage{ContextWindow: *model.ContextLength}
	}
	return uiutils.ContextUsageFrom(&measured, *model.ContextLength)
}

// estimatedContextTokens 粗估首轮前系统提示词占用的 token 数，按模式缓存。
func (c *TUIChat) estimatedContextTokens() int {
	if services.Services.SystemMessage == nil {
		return 0
	}
	fullMode := session.GetSessionFullMode()
	if c.contextEstimateMode == c.Mode && c.contextEstimateFullMode == fullMode {
		return c.contextEstimateTokens
	}
	prompt := services.Services.SystemMessage.GetSystemMessage(permissions.PermissionMode(c.Mode))
	c.contextEstimateMode = c.Mode
	c.contextEstimateFullMode = fullMode
	c.contextEstimateTokens = corecontext.EstimateContextTextTokens(prompt)
	return c.contextEstimateTokens
}

func (c *TUIChat) inputBuffer() *TextBuffer {
	if c.buf == nil {
		c.buf = NewTextBuffer(c.InputBuffer)
		c.vimBuffer = newTuiVimBuffer(c.buf)
	}
	return c.buf
}

func (c *TUIChat) syncInput() {
	c.InputBuffer = c.inputBuffer().Text()
	c.SlashSelected = 0
	c.composerSelection = nil
	c.syncFileSearchState()
	c.syncSkillSearchState()
}

func (c *TUIChat) setInput(text string) {
	c.inputBuffer().SetText(text)
	c.inputBuffer().SetCursor(len([]rune(text)))
	c.InputBuffer = text
	c.SlashSelected = 0
	c.composerSelection = nil
	c.syncFileSearchState()
	c.syncSkillSearchState()
}

// setHistoryInput 回填历史条目：不触发补全层，避免历史文本把输入框锁进建议状态。
func (c *TUIChat) setHistoryInput(text string) {
	c.inputBuffer().SetText(text)
	c.inputBuffer().SetCursor(len([]rune(text)))
	c.InputBuffer = text
	c.SlashSelected = 0
	c.composerSelection = nil
	c.closeFileSearch()
	c.showSkillSearch = false
	c.skillSearchFilter = ""
}

func (c *TUIChat) inputHistory() *coreutils.InputHistory {
	if c.history == nil {
		c.history = coreutils.NewInputHistory()
	}
	return c.history
}

// ClearInput 清空输入框（Ctrl+C 先清输入再退出）。
func (c *TUIChat) ClearInput() {
	c.closeFileSearch()
	c.setInput("")
	c.inputBuffer().SetCursor(0)
	c.historyNavActive = false
	c.HistoryIndex = 0
	if c.history != nil {
		c.history.ResetNavigation()
	}
}

func (c *TUIChat) syncFileSearchState() {
	text := c.InputBuffer
	trimmed := strings.TrimLeftFunc(text, isSpaceRune)
	if c.IsRemoteMode || strings.HasPrefix(trimmed, "!") || strings.HasPrefix(trimmed, "/") {
		c.closeFileSearch()
		return
	}
	cursor := c.inputBuffer().Cursor()
	before := tuiRunePrefix(text, cursor)
	cursor = utf8.RuneCountInString(before)
	index := activeFileSearchAtIndex(before)
	if index == -1 {
		c.closeFileSearch()
		return
	}
	c.openFileSearch(tuiRuneSlice(before, index+1, cursor))
}

// closeFileSearch 关闭 @ 文件建议菜单并丢掉索引快照与候选缓存。
func (c *TUIChat) closeFileSearch() {
	c.showFileSearch = false
	c.fileSearchFilter = ""
	c.selectedFileIndex = 0
	c.atSources, c.atAgents, c.atResources = nil, nil, nil
	c.atItemsValid = false
}

// openFileSearch 打开 @ 文件建议菜单；过滤词没变时保留上次的候选。
func (c *TUIChat) openFileSearch(filter string) {
	if !c.showFileSearch || c.fileSearchFilter != filter {
		c.atItemsValid = false
	}
	c.showFileSearch = true
	c.fileSearchFilter = filter
	c.selectedFileIndex = 0
}

// activeInlineReference 看光标前的当前 token 是否触发内联引用候选：
// `skill:`/`skills:` 只列技能，`plugin:`/`plugins:` 只列插件，正文中间的 `/` 两类都列。
// 输入框顶层的 `/` 属于斜杠命令面板，不在这里处理。
func (c *TUIChat) activeInlineReference() (scope, query string, ok bool) {
	trimmed := strings.TrimLeftFunc(c.InputBuffer, isSpaceRune)
	if c.IsRemoteMode || strings.HasPrefix(trimmed, "!") {
		return "", "", false
	}
	before := tuiRunePrefix(c.InputBuffer, c.inputBuffer().Cursor())
	tokenStart := strings.LastIndexFunc(before, isSpaceRune) + 1
	token := before[tokenStart:]
	if token == "" {
		return "", "", false
	}
	firstNonSpace := len(before) - len(strings.TrimLeftFunc(before, isSpaceRune))
	if tokenStart == firstNonSpace && strings.HasPrefix(token, "/") {
		return "", "", false
	}
	lower := strings.ToLower(token)
	switch {
	case strings.HasPrefix(lower, "skills:"):
		return "skill", token[len("skills:"):], true
	case strings.HasPrefix(lower, "skill:"):
		return "skill", token[len("skill:"):], true
	case strings.HasPrefix(lower, "plugins:"):
		return "plugin", token[len("plugins:"):], true
	case strings.HasPrefix(lower, "plugin:"):
		return "plugin", token[len("plugin:"):], true
	case strings.HasPrefix(token, "/"):
		return "any", token[1:], true
	}
	return "", "", false
}

// referenceSuggestionItems 按触发范围返回内联引用候选。
func (c *TUIChat) referenceSuggestionItems(scope, query string) []SuggestionItem {
	var items []SuggestionItem
	if scope == "skill" || scope == "any" {
		items = append(items, SkillSuggestionItems(c.skillSources(), query)...)
	}
	if scope == "plugin" || scope == "any" {
		items = append(items, PluginSuggestionItems(c.pluginSources(), query)...)
	}
	return items
}

// syncSkillSearchState 在输入框里出现内联引用 token 时打开候选列表，按 token 内容过滤。
func (c *TUIChat) syncSkillSearchState() {
	scope, query, ok := c.activeInlineReference()
	if !ok || len(c.referenceSuggestionItems(scope, query)) == 0 {
		// 对不上任何已存在条目时当普通文本，不弹空列表。
		c.showSkillSearch = false
		return
	}
	c.skillSearchFilter = query
	c.showSkillSearch = true
	c.selectedSkillIndex = 0
}

// pluginSources 返回已安装插件清单；首次需要时读取一次。
func (c *TUIChat) pluginSources() []PluginReference {
	if !c.pluginRefsLoaded {
		if cwd, err := os.Getwd(); err == nil {
			if snapshot, err := plugins.ListInstalledPlugins(cwd); err == nil {
				for _, plugin := range snapshot.Plugins {
					c.pluginRefs = append(c.pluginRefs, PluginReference{Name: plugin.Name, Description: plugin.Description, Path: plugin.Path})
				}
			}
		}
		c.pluginRefsLoaded = true
	}
	return c.pluginRefs
}

// skillSources 返回可用技能；首次需要时读取一次技能注册表。
func (c *TUIChat) skillSources() []coreutils.Skill {
	if !c.skillsLoaded {
		c.skills = coreutils.LoadMarkdownSkills().Skills
		c.skillsLoaded = true
	}
	return c.skills
}

func (c *TUIChat) atSuggestionSources() (files, agents, resources []SuggestionSource) {
	if services.Services.FileIndex != nil {
		for _, file := range services.Services.FileIndex.GetState().Files {
			files = append(files, SuggestionSource{Path: file.Path, DisplayName: file.DisplayName})
		}
	}
	if services.Services.Model != nil {
		state := services.Services.Model.GetState()
		if state.Model != nil && state.Assistant != nil {
			for _, model := range state.Assistant.Models {
				for _, role := range model.Roles {
					if role == "subagent" {
						agents = append(agents, SuggestionSource{Name: model.Name, Description: model.Title})
						break
					}
				}
			}
		}
	}
	return files, agents, resources
}

func (c *TUIChat) atSuggestions() []SuggestionItem {
	if !c.showFileSearch {
		return nil
	}
	if c.atItemsValid && c.atFilter == c.fileSearchFilter {
		return c.atItems
	}
	if c.atSources == nil {
		c.atSources, c.atAgents, c.atResources = c.atSuggestionSources()
	}
	c.atItems = mergeSuggestionGroups(
		fileSuggestionItems(c.atSources, c.fileSearchFilter),
		filterSuggestionItems(agentSuggestionItems(c.atAgents), c.fileSearchFilter),
		filterSuggestionItems(mcpSuggestionItems(c.atResources), c.fileSearchFilter),
	)
	c.atFilter = c.fileSearchFilter
	c.atItemsValid = true
	return c.atItems
}

func (c *TUIChat) fileSuggestionLines() []string {
	if !c.showFileSearch {
		return nil
	}
	items := c.atSuggestions()
	th := tuiTheme()
	if len(items) == 0 {
		return []string{tuiStyle(i18n.T("files.noMatches", nil), th.Text.Secondary, false, false, false)}
	}
	selected := clampInt(c.selectedFileIndex, 0, len(items)-1)
	start := maxInt(0, minInt(selected-maxVisibleSuggestions/2, len(items)-maxVisibleSuggestions))
	end := minInt(len(items), start+maxVisibleSuggestions)
	lines := make([]string, 0, end-start+1)
	rowItems := make([]int, 0, end-start+2)
	for index := start; index < end; index++ {
		pointer := "  "
		if index == selected {
			pointer = "> "
		}
		row := pointer + suggestionDisplay(items[index])
		if items[index].Description != "" {
			row += "  " + items[index].Description
		}
		lines = append(lines, tuiStyle(row, th.Text.Primary, index == selected, false, false))
		rowItems = append(rowItems, index)
	}
	lines = append(lines, tuiStyle("("+itoa(selected+1)+"/"+itoa(len(items))+")", th.Text.Secondary, false, false, false))
	rowItems = append(rowItems, -1)
	c.paletteRowItems = rowItems
	return lines
}

func (c *TUIChat) skillSuggestions() []SuggestionItem {
	if !c.showSkillSearch {
		return nil
	}
	scope, query, ok := c.activeInlineReference()
	if !ok {
		return nil
	}
	return c.referenceSuggestionItems(scope, query)
}

// skillSuggestionLines 渲染输入框下方的技能二级列表：`skill:<名称>` 加灰字说明，五行的滑动窗口。
func (c *TUIChat) skillSuggestionLines() []string {
	if !c.showSkillSearch {
		return nil
	}
	items := c.skillSuggestions()
	th := tuiTheme()
	if len(items) == 0 {
		return nil
	}
	selected := clampInt(c.selectedSkillIndex, 0, len(items)-1)
	start := maxInt(0, minInt(selected-maxVisibleSuggestions/2, len(items)-maxVisibleSuggestions))
	end := minInt(len(items), start+maxVisibleSuggestions)
	lines := make([]string, 0, end-start+1)
	rowItems := make([]int, 0, end-start+2)
	for index := start; index < end; index++ {
		isSelected := index == selected
		pointer, color := "  ", th.Text.Primary
		if isSelected {
			pointer, color = "> ", th.Accent
		}
		row := tuiStyle(pointer, th.Accent, false, false, false) + tuiStyle(items[index].Label, color, isSelected, false, false)
		if items[index].Description != "" {
			row += "  " + tuiStyle(items[index].Description, th.Text.Secondary, false, false, true)
		}
		lines = append(lines, row)
		rowItems = append(rowItems, index)
	}
	lines = append(lines, tuiStyle("("+itoa(selected+1)+"/"+itoa(len(items))+")", th.Text.Secondary, false, false, false))
	rowItems = append(rowItems, -1)
	c.paletteRowItems = rowItems
	return lines
}

// acceptSkillSuggestion 把选中的 `skill:<名称>` / `plugin:<名称>` 写回输入框，替换正在输入的 token。
func (c *TUIChat) acceptSkillSuggestion(item SuggestionItem) {
	runes := []rune(c.InputBuffer)
	cursor := clampInt(c.inputBuffer().Cursor(), 0, len(runes))
	start := cursor
	for start > 0 && !isSpaceRune(runes[start-1]) {
		start--
	}
	tail := string(runes[cursor:])
	separator := " "
	if strings.HasPrefix(tail, " ") || strings.HasPrefix(tail, "\n") {
		separator = ""
	}
	inserted := []rune(item.InsertText)
	out := make([]rune, 0, len(runes)+len(inserted)+1)
	out = append(out, runes[:start]...)
	out = append(out, inserted...)
	out = append(out, []rune(separator)...)
	out = append(out, runes[cursor:]...)
	c.setInput(string(out))
	c.inputBuffer().SetCursor(start + len(inserted) + len([]rune(separator)))
	c.showSkillSearch = false
}

func (c *TUIChat) handleSkillSuggestionKey(key lo18Key) bool {
	if !c.showSkillSearch {
		return false
	}
	items := c.skillSuggestions()
	if len(items) == 0 {
		return false
	}
	switch {
	case key.UpArrow:
		if len(items) > 0 {
			if c.selectedSkillIndex > 0 {
				c.selectedSkillIndex--
			} else {
				c.selectedSkillIndex = len(items) - 1
			}
		}
		return true
	case key.DownArrow:
		if len(items) > 0 {
			if c.selectedSkillIndex < len(items)-1 {
				c.selectedSkillIndex++
			} else {
				c.selectedSkillIndex = 0
			}
		}
		return true
	case key.Return || key.Tab:
		if len(items) > 0 {
			c.acceptSkillSuggestion(items[clampInt(c.selectedSkillIndex, 0, len(items)-1)])
			return true
		}
		return false
	}
	return false
}

func (c *TUIChat) acceptAtSuggestion(item SuggestionItem) {
	runes := []rune(c.InputBuffer)
	cursor := c.inputBuffer().Cursor()
	if cursor > len(runes) {
		cursor = len(runes)
	}
	firstAtIndex := activeFileSearchAtIndex(string(runes[:cursor]))
	if firstAtIndex == -1 {
		return
	}
	beforeAt := string(runes[:firstAtIndex])
	afterCursor := string(runes[cursor:])
	atEnd := afterCursor == ""
	separator := " "
	if item.IsDirectory || (!atEnd && len(afterCursor) > 0 && isSpaceRune(rune(afterCursor[0]))) {
		separator = ""
	}
	newText := beforeAt + "@" + item.InsertText + separator + afterCursor
	newCursor := firstAtIndex + 1 + len([]rune(item.InsertText)) + len([]rune(separator))
	c.setInput(newText)
	c.inputBuffer().SetCursor(newCursor)
	c.InputBuffer = newText
	if item.IsDirectory {
		// 选中的是目录：补上 `/` 后菜单留在原地，接着列这一层的内容。
		c.syncFileSearchState()
	} else {
		c.closeFileSearch()
	}
	if item.FilePath != "" && c.OnFileAttached != nil {
		AttachFileContent(c.OnFileAttached, item.FilePath)
	}
}

// handleFileSuggestionKey 只吃掉菜单里的导航与确认键；其它键（退格、字符、光标移动）
// 照常改输入框，菜单是否还开着由 syncFileSearchState 跟着文本重新判断。
func (c *TUIChat) handleFileSuggestionKey(key lo18Key) bool {
	if !c.showFileSearch {
		return false
	}
	switch {
	case key.UpArrow:
		items := c.atSuggestions()
		if len(items) > 0 {
			if c.selectedFileIndex > 0 {
				c.selectedFileIndex--
			} else {
				c.selectedFileIndex = len(items) - 1
			}
		}
		return true
	case key.DownArrow:
		items := c.atSuggestions()
		if len(items) > 0 {
			if c.selectedFileIndex < len(items)-1 {
				c.selectedFileIndex++
			} else {
				c.selectedFileIndex = 0
			}
		}
		return true
	case (key.Return && !key.Shift) || key.Tab:
		items := c.atSuggestions()
		if len(items) > 0 {
			c.acceptAtSuggestion(items[clampInt(c.selectedFileIndex, 0, len(items)-1)])
			return true
		}
		return false
	}
	return false
}

func slashCommandsFromUIItems(items []SlashCommandUIItem) []SlashCommand {
	out := make([]SlashCommand, 0, len(items))
	for _, item := range items {
		out = append(out, SlashCommand{
			Name:         item.Name,
			Description:  item.resolvedDescription(),
			Category:     item.Category,
			RunsDirectly: item.RunsDirectly,
			Subcommands:  slashCommandsFromUIItems(item.Subcommands),
		})
	}
	return out
}

// slashPaletteState 解析当前输入所在层级与过滤后的候选（支持子命令树）。
func (c *TUIChat) slashPaletteState() (slashParse, []SlashCommand) {
	if c.historyNavActive || !startsWithSlashCommand(c.InputBuffer) {
		return slashParse{}, nil
	}
	tree := slashCommandsFromUIItems(c.SlashCommands)
	parsed := compParseSlashInput(c.InputBuffer, len([]rune(c.InputBuffer)), tree)
	if !parsed.active {
		return parsed, nil
	}
	matches := parsed.level
	if parsed.filter != "" {
		// 空查询保留注册顺序，只有输入了前缀才按前缀优先级排序。
		matches = compFilterSlashLevel(parsed.level, parsed.filter)
	}
	if len(parsed.path) == 0 {
		matches = c.appendInlinePaletteEntries(matches, parsed.filter)
	}
	return parsed, matches
}

// appendInlinePaletteEntries 把 /skills 命令与 `skill:<名称>` 内联条目归成一组，
// /plugins 命令与 `plugin:<名称>` 归成一组，命令本身在组内排第一。
func (c *TUIChat) appendInlinePaletteEntries(matches []SlashCommand, filter string) []SlashCommand {
	skillQuery, pluginQuery := filter, filter
	if skillQuery != "" && strings.HasPrefix(strings.ToLower("skill:"), strings.ToLower(skillQuery)) {
		// 输入 /ski 这类前缀时把所有技能列出来，方便直接选。
		skillQuery = ""
	}
	if pluginQuery != "" && strings.HasPrefix(strings.ToLower("plugin:"), strings.ToLower(pluginQuery)) {
		pluginQuery = ""
	}
	rest := make([]SlashCommand, 0, len(matches)+8)
	var skillGroup, pluginGroup []SlashCommand
	for _, match := range matches {
		switch match.Name {
		case "skills":
			skillGroup = append(skillGroup, match)
		case "plugins":
			pluginGroup = append(pluginGroup, match)
		default:
			rest = append(rest, match)
		}
	}
	for _, item := range SkillSuggestionItems(c.skillSources(), skillQuery) {
		skillGroup = append(skillGroup, SlashCommand{Name: item.Label, Description: item.Description, Category: "skill"})
	}
	needle := strings.ToLower(strings.TrimSpace(pluginQuery))
	appendPluginCommand := func(name, description string) {
		if name == "" {
			return
		}
		if needle != "" && !strings.Contains(strings.ToLower(name+" "+description), needle) {
			return
		}
		pluginGroup = append(pluginGroup, SlashCommand{Name: name, Description: description, Category: "plugin"})
	}
	if loaded := plugins.LoadAllPlugins(); len(loaded.Commands) > 0 {
		for _, command := range loaded.Commands {
			appendPluginCommand(command.Name, command.Description)
		}
	}
	for _, command := range plugins.TUICommands() {
		appendPluginCommand(command.Name, command.Description)
	}
	for _, item := range PluginSuggestionItems(c.pluginSources(), pluginQuery) {
		pluginGroup = append(pluginGroup, SlashCommand{Name: item.Label, Description: item.Description, Category: "plugin"})
	}
	rest = append(rest, skillGroup...)
	rest = append(rest, pluginGroup...)
	return rest
}

// slashPaletteGroup 返回补全行所属分组：技能命令与其内联条目同组，插件同理。
func slashPaletteGroup(command SlashCommand) string {
	switch {
	case command.Category == "skill" || command.Name == "skills":
		return "skill"
	case command.Category == "plugin" || command.Name == "plugins":
		return "plugin"
	}
	return ""
}

// slashPaletteLabel 是补全行的名称：内联条目本身就是 skill:<名称>/plugin:<名称>，命令加前缀 /。
func slashPaletteLabel(command SlashCommand) string {
	if command.Category == "skill" || (command.Category == "plugin" && strings.HasPrefix(command.Name, "plugin:")) {
		return command.Name
	}
	return "/" + command.Name
}

// slashPaletteMatches 返回当前层级的候选命令。
func (c *TUIChat) slashPaletteMatches() []SlashCommand {
	_, matches := c.slashPaletteState()
	return matches
}

// slashPaletteLines 返回输入框以 / 开头时的命令候选与导航提示，最多显示 5 条并跟随选中项滚动。
func (c *TUIChat) slashPaletteLines() []string {
	if c.historyNavActive {
		return nil
	}
	parsed, filtered := c.slashPaletteState()
	if len(filtered) == 0 {
		if parsed.active && strings.HasPrefix(c.InputBuffer, "/") {
			return []string{tuiStyle(i18n.T("commands.noMatches", nil), tuiTheme().Text.Secondary, false, false, false)}
		}
		return nil
	}
	th := tuiTheme()
	selected := clampInt(c.SlashSelected, 0, len(filtered)-1)
	first := maxInt(0, minInt(selected-(slashMaxVisibleCommands-1), len(filtered)-slashMaxVisibleCommands))
	end := minInt(len(filtered), first+slashMaxVisibleCommands)
	maxNameLen := 0
	for _, command := range filtered[first:end] {
		if n := len([]rune(slashPaletteLabel(command))); n > maxNameLen {
			maxNameLen = n
		}
	}
	nameWidth := minInt(maxNameLen+6, maxInt(10, c.Props.Columns*45/100))
	lines := make([]string, 0, end-first+3)
	rowItems := make([]int, 0, end-first+3)
	if len(parsed.path) > 0 {
		lines = append(lines, tuiStyle("-- /"+strings.Join(parsed.path, " ")+" --", th.Text.Secondary, false, false, false))
		rowItems = append(rowItems, -1)
	}
	groupHeaderShown := map[string]bool{}
	for index := first; index < end; index++ {
		isSelected := index == selected
		pointer := "  "
		if isSelected {
			pointer = "> "
		}
		isInline := filtered[index].Category == "skill" || filtered[index].Category == "plugin"
		if isInline && isSelected {
			pointer = "→ "
		}
		group := slashPaletteGroup(filtered[index])
		if group != "" && !groupHeaderShown[group] {
			headerKey := "plugins.browser.groupSkills"
			if group == "plugin" {
				headerKey = "plugins.browser.groupPlugins"
			}
			lines = append(lines, tuiStyle(i18n.T(headerKey, nil), th.Text.Primary, true, false, false))
			rowItems = append(rowItems, -1)
			groupHeaderShown[group] = true
		}
		description := truncateDescription(filtered[index].Description)
		label := lo18PadRight(slashPaletteLabel(filtered[index]), nameWidth)
		nameColor := th.Text.Primary
		descColor := th.Text.Secondary
		if isSelected {
			nameColor = th.Accent
			descColor = th.Text.Primary
		}
		lines = append(lines, tuiStyle(pointer, th.Accent, false, false, false)+
			tuiStyle(label, nameColor, isSelected, false, false)+"  "+
			tuiStyle(description, descColor, false, false, false))
		rowItems = append(rowItems, index)
	}
	hint := "(" + itoa(selected+1) + "/" + itoa(len(filtered)) + ")"
	lines = append(lines, tuiStyle(hint, th.Text.Secondary, false, false, false))
	rowItems = append(rowItems, -1)
	c.paletteRowItems = rowItems
	return lines
}

// slashPaletteAccept 接受当前选中的条目：Enter 与 Tab 都只把命令或内联引用插入输入框
// 并补一个空格，由用户补完参数后再按 Enter 发送；子命令层级（如 /language zh-CN）也先插入再执行。
func (c *TUIChat) slashPaletteAccept(execute bool) {
	parsed, filtered := c.slashPaletteState()
	if len(filtered) == 0 {
		return
	}
	selected := clampInt(c.SlashSelected, 0, len(filtered)-1)
	command := filtered[selected]
	if command.Category == "skill" || command.Category == "plugin" {
		c.setInput(command.Name + " ")
		return
	}
	path := append(append([]string{}, parsed.path...), command.Name)
	c.setInput("/" + strings.Join(path, " ") + " ")
	c.SlashSelected = 0
}

func (c *TUIChat) transcriptCapacity() int {
	status := len(c.statusLines())
	composer := len(c.composerLines())
	extra := 0
	if c.InputBuffer != "" {
		extra += len(c.slashPaletteLines())
	}
	capacity := c.Props.Rows - status - composer - extra
	return maxInt(1, capacity)
}

// HandleKey 处理一次按键。
func (c *TUIChat) HandleKey(input string, key lo18Key) {
	c.drainVoiceText()
	c.drainVoiceNotice()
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
	if c.handleContextMenuKey(input, key) {
		return
	}
	if c.historySearchActive {
		c.handleHistorySearchKey(input, key)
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
	if c.hasTranscriptSelection() {
		if key.Escape {
			c.transcriptSelection = nil
			return
		}
		if key.Ctrl && key.Shift && input == "c" {
			c.copyTranscriptSelection()
			return
		}
		if key.Ctrl && key.Shift && input == "a" {
			c.selectAllTranscript()
			return
		}
		if input != "" && !key.Ctrl && !key.Meta {
			c.transcriptSelection = nil
		}
	}
	if c.handleVimKey(input, key) {
		return
	}
	if key.Escape {
		if c.Voice != nil && !c.IsRemoteMode && c.Voice.Cancel() {
			return
		}
		c.handleEscape()
		return
	}
	if !c.historyNavActive && c.handleSkillSuggestionKey(key) {
		return
	}
	if !c.historyNavActive && c.handleFileSuggestionKey(key) {
		return
	}
	if c.Voice != nil && !c.IsRemoteMode && key.Ctrl && input == "q" {
		c.Voice.Toggle()
		return
	}
	if key.Ctrl && input == "f" && !key.Meta {
		c.historySearchStart()
		return
	}
	if key.Ctrl && input == "p" && !key.Meta {
		c.OpenScreen("palette")
		return
	}
	if c.matchesCommand(keypkg.CommandClearScreen, input, key) {
		c.clearScreen()
		return
	}
	if c.matchesCommand(keypkg.CommandExit, input, key) {
		c.requestExit()
		return
	}
	if c.matchesCommand(keypkg.CommandShowMoreLines, input, key) || c.matchesCommand(keypkg.CommandExpandPaste, input, key) {
		ToggleReasoningExpanded()
		ToggleToolOutputExpanded()
		return
	}
	if key.Ctrl && !key.Meta && !key.Shift && input == "t" {
		c.mouseCapture = !c.mouseCapture
		return
	}
	if c.matchesCommand(keypkg.CommandShowFullTodos, input, key) {
		ToggleTodoExpanded()
		return
	}
	if c.matchesCommand(keypkg.CommandToggleBackgroundShell, input, key) {
		coreutils.BackgroundSignal.SignalBackground()
		return
	}
	if key.Ctrl && input == "x" && !key.Meta {
		c.dropQueuedMessage()
		return
	}
	if c.matchesCommand(keypkg.CommandReverseSearch, input, key) {
		c.restoreQueuedMessage()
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
		if len(c.slashPaletteMatches()) > 0 {
			c.slashPaletteAccept(false)
			return
		}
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
		c.jumpToLatest()
		return
	}
	if key.Ctrl && key.Home {
		c.scrollToTop()
		return
	}
	if key.WheelUp {
		c.wheelUp()
		return
	}
	if key.WheelDown {
		c.wheelDown()
		return
	}
	if key.Return {
		if key.Shift || key.Meta || c.matchesCommand(keypkg.CommandNewline, input, key) {
			c.inputBuffer().InsertText("\n")
			c.syncInput()
			return
		}
		if len(c.slashPaletteMatches()) > 0 {
			c.slashPaletteAccept(true)
			return
		}
		c.submitInput()
		return
	}
	if c.matchesCommand(keypkg.CommandMoveLeft, input, key) {
		c.inputBuffer().MoveLeft()
		return
	}
	if c.matchesCommand(keypkg.CommandMoveRight, input, key) {
		c.inputBuffer().MoveRight()
		return
	}
	if c.matchesCommand(keypkg.CommandMoveWordLeft, input, key) {
		c.inputBuffer().MoveWordLeft()
		return
	}
	if c.matchesCommand(keypkg.CommandMoveWordRight, input, key) {
		c.inputBuffer().MoveWordRight()
		return
	}
	if c.matchesCommand(keypkg.CommandHome, input, key) {
		c.inputBuffer().MoveToStart()
		return
	}
	if c.matchesCommand(keypkg.CommandEnd, input, key) {
		c.inputBuffer().MoveToEnd()
		return
	}
	multiline := strings.Contains(c.InputBuffer, "\n")
	if key.UpArrow {
		if !c.historyNavActive {
			if matches := c.slashPaletteMatches(); len(matches) > 0 {
				if c.SlashSelected > 0 {
					c.SlashSelected--
				} else {
					c.SlashSelected = len(matches) - 1
				}
				return
			}
		}
		if !multiline || c.historyNavActive {
			if entry := c.inputHistory().NavigateUp(c.InputBuffer); entry != nil {
				c.historyNavActive = true
				c.HistoryIndex, _, _ = c.inputHistory().NavigationPosition()
				c.setHistoryInput(*entry)
			}
		}
		return
	}
	if key.DownArrow {
		if !c.historyNavActive {
			if matches := c.slashPaletteMatches(); len(matches) > 0 {
				if c.SlashSelected < len(matches)-1 {
					c.SlashSelected++
				} else {
					c.SlashSelected = 0
				}
				return
			}
		}
		if !multiline || c.historyNavActive {
			if entry := c.inputHistory().NavigateDown(); entry != nil {
				c.setHistoryInput(*entry)
			} else {
				c.setHistoryInput("")
			}
			if _, _, active := c.inputHistory().NavigationPosition(); active {
				c.HistoryIndex, _, _ = c.inputHistory().NavigationPosition()
			} else {
				c.historyNavActive = false
				c.HistoryIndex = 0
			}
		}
		return
	}
	if c.matchesCommand(keypkg.CommandDeleteWordBackward, input, key) {
		c.inputBuffer().DeleteWordBackward()
		c.syncInput()
		return
	}
	if c.matchesCommand(keypkg.CommandDeleteWordForward, input, key) {
		c.inputBuffer().DeleteWordForward()
		c.syncInput()
		return
	}
	if c.matchesCommand(keypkg.CommandDeleteCharLeft, input, key) {
		c.inputBuffer().DeleteBackward()
		c.syncInput()
		return
	}
	if c.matchesCommand(keypkg.CommandDeleteCharRight, input, key) {
		c.inputBuffer().DeleteForward()
		c.syncInput()
		return
	}
	if c.matchesCommand(keypkg.CommandKillLineLeft, input, key) {
		c.ClearInput()
		return
	}
	if c.matchesCommand(keypkg.CommandKillLineRight, input, key) {
		c.deleteToLineEnd()
		return
	}
	if c.matchesCommand(keypkg.CommandPasteClipboard, input, key) {
		c.handlePasteClipboard()
		return
	}
	if !key.Ctrl && !key.Meta && input != "" {
		c.historyNavActive = false
		c.HistoryIndex = 0
		c.inputBuffer().InsertPaste(input)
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
	if c.historyNavActive {
		c.historyNavActive = false
		c.HistoryIndex = 0
		c.inputHistory().ResetNavigation()
		return
	}
	if c.showSkillSearch {
		c.showSkillSearch = false
		return
	}
	if c.showFileSearch {
		c.closeFileSearch()
		return
	}
	if len(c.slashPaletteLines()) > 0 {
		parsed, _ := c.slashPaletteState()
		if len(parsed.path) > 0 {
			c.setInput("/" + strings.Join(parsed.path, " "))
			c.SlashSelected = 0
			return
		}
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

// handlePasteClipboard 先尝试图片剪贴板，没有图片时退回纯文本粘贴。
func (c *TUIChat) handlePasteClipboard() {
	if image := tuiReadClipboardImage(cliutils.ClipboardReadOptions{}); image != nil && len(image.Bytes) > 0 {
		if _, err := c.inputBuffer().AddImage(image.Bytes); err != nil {
			c.SetStatusMessage(err.Error())
			return
		}
		c.syncInput()
		return
	}
	if text, ok := cliutils.ReadClipboardText(cliutils.ReadClipboardOptions{}); ok && text != "" {
		c.inputBuffer().InsertPaste(text)
		c.syncInput()
	}
}

// insertPasteText 接收终端的粘贴消息：大段文本折叠成占位符，输入框保持一行。
func (c *TUIChat) insertPasteText(text string) {
	if text == "" {
		return
	}
	c.inputBuffer().InsertPaste(text)
	c.syncInput()
}

var tuiReadClipboardImage = cliutils.ReadClipboardImage

func (c *TUIChat) submitInput() {
	c.inputBuffer().ExpandAllPasteBlocks()
	text := strings.TrimSpace(c.inputBuffer().Text())
	if text == "" {
		return
	}
	if text == "/voice" && c.Voice != nil && !c.IsRemoteMode {
		c.ClearInput()
		c.Voice.Toggle()
		return
	}
	images := c.inputBuffer().GetAllImages()
	c.inputHistory().AddEntry(text)
	c.ClearInput()
	c.EditSelectorOpen = false
	if len(images) > 0 && c.OnSubmitImages != nil {
		c.OnSubmitImages(text, images)
	} else if c.OnSubmit != nil {
		c.OnSubmit(text)
	}
	// 记录用户消息，保持对话区稳定（真正的回合由宿主接管）。
	c.ChatHistory = append(c.ChatHistory, core.ChatHistoryItem{
		Message: core.ChatMessage{Role: "user", Content: text},
	})
}

// scrollBy 相对滚动若干行：跟随尾部时从内容末尾起算，滚回末尾时恢复跟随。
func (c *TUIChat) scrollBy(rows int) {
	if rows == 0 {
		return
	}
	lines := c.transcriptContentLines()
	capacity := c.transcriptCapacity()
	maxStart := maxInt(0, len(lines)-capacity)
	start := c.effectiveStart(len(lines), capacity)
	next := clampInt(start+rows, 0, maxStart)
	c.scrollTop = next
	c.following = next >= maxStart
}

// jumpToLatest 滚动到底部并恢复跟随尾部。
func (c *TUIChat) jumpToLatest() {
	c.following = true
	c.scrollTop = 0
}

func (c *TUIChat) scrollToTop() {
	lines := c.transcriptContentLines()
	capacity := c.transcriptCapacity()
	maxStart := maxInt(0, len(lines)-capacity)
	c.scrollTop = 0
	c.following = maxStart == 0
}

func (c *TUIChat) pageUp() {
	c.scrollBy(-maxInt(1, c.transcriptCapacity()-1))
}

func (c *TUIChat) pageDown() {
	c.scrollBy(maxInt(1, c.transcriptCapacity()-1))
}

// wheelLines 把滚轮事件换算成行数：孤立一格走一行，快速连续滚动按间隔加速
// （最多 6 行），同一格内连发的细粒度事件仍按一行计。
func (c *TUIChat) wheelLines(direction int) int {
	now := c.now()
	gap := now.Sub(c.wheelLastAt).Milliseconds()
	same := direction == c.wheelLastDir && gap <= 200
	c.wheelLastAt = now
	c.wheelLastDir = direction
	if !same {
		c.wheelAverageGapMs = 0
		c.wheelCarry = 0
		return 1
	}
	if gap < 5 {
		return 1
	}
	if c.wheelAverageGapMs == 0 {
		c.wheelAverageGapMs = float64(gap)
	} else {
		c.wheelAverageGapMs = (c.wheelAverageGapMs + float64(gap)) / 2
	}
	lines := math.Min(6, math.Max(1, 100/c.wheelAverageGapMs)) + c.wheelCarry
	whole := math.Floor(lines)
	c.wheelCarry = lines - whole
	return int(whole)
}

func (c *TUIChat) wheelUp() {
	c.scrollBy(-c.wheelLines(-1))
}

func (c *TUIChat) wheelDown() {
	c.scrollBy(c.wheelLines(1))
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

// tuiComposerVisualLine 是输入框的一条视觉行，记录它来自哪个逻辑行/起始码点列。
type tuiComposerVisualLine struct {
	text     string
	logical  int
	startCol int
}

// composerVisualLines 按终端可用宽度把输入文本折成视觉行；结果按文本与宽度缓存。
func (c *TUIChat) composerVisualLines() []tuiComposerVisualLine {
	return c.composerLayout().rows
}

func (c *TUIChat) composerTextLines() []string {
	return c.composerLayout().texts
}

func (c *TUIChat) composerVisualToLogicalMap() [][2]int {
	layout := c.composerVisualLines()
	out := make([][2]int, 0, len(layout))
	for _, line := range layout {
		out = append(out, [2]int{line.logical, line.startCol})
	}
	return out
}

func (c *TUIChat) composerPointAt(row, col int) (selection.VisualPoint, string, bool) {
	lineIndex := row - c.composerInputTopRow
	if row < 0 || lineIndex < 0 || lineIndex >= c.composerInputLineCount {
		return selection.VisualPoint{}, "", false
	}
	layoutIndex := c.composerScroll + lineIndex
	rows := c.composerVisualLines()
	if layoutIndex < 0 || layoutIndex >= len(rows) {
		return selection.VisualPoint{}, "", false
	}
	line := rows[layoutIndex].text
	x := col - 2
	if x < 0 {
		x = 0
	}
	pointCol := selection.VisualColFromX(line, x)
	if n := utf8.RuneCountInString(line); pointCol > n {
		pointCol = n
	}
	return selection.VisualPoint{Row: layoutIndex, Col: pointCol}, line, true
}

func (c *TUIChat) moveComposerCursorTo(point selection.VisualPoint) {
	layout := c.composerVisualLines()
	if point.Row < 0 || point.Row >= len(layout) {
		return
	}
	target := layout[point.Row]
	text := c.inputBuffer().Text()
	logicalLines := strings.Split(text, "\n")
	offset := 0
	for row := 0; row < target.logical && row < len(logicalLines); row++ {
		offset += len([]rune(logicalLines[row])) + 1
	}
	lineLen := 0
	if target.logical < len(logicalLines) {
		lineLen = len([]rune(logicalLines[target.logical]))
	}
	col := target.startCol + point.Col
	if col > lineLen {
		col = lineLen
	}
	if col < 0 {
		col = 0
	}
	offset += col
	c.inputBuffer().SetCursor(offset)
	c.InputBuffer = c.inputBuffer().Text()
	c.SlashSelected = 0
}

// HandleComposerMouse 处理输入框上的鼠标按下、拖动与松开；坐标是屏幕 0 起行列。
// HandleModalMouse 把屏幕坐标（0 起行）转发给当前弹窗的鼠标处理。
func (c *TUIChat) HandleModalMouse(screenRow, col int, kind string) bool {
	if c.modal == nil {
		return false
	}
	handler, ok := c.modal.(MouseModal)
	if !ok {
		return false
	}
	return handler.HandleMouse(screenRow-c.modalTop, col, kind)
}

func (c *TUIChat) HandleComposerMouse(row, col int, kind string) bool {
	if !c.InputHasFocus() {
		return false
	}
	if kind == "press" {
		if c.todoComposerRow >= 0 && row == c.composerTop+c.todoComposerRow {
			ToggleTodoExpanded()
			return true
		}
		if c.goalComposerRow >= 0 && row == c.composerTop+c.goalComposerRow {
			c.goalCollapsed = !c.goalCollapsed
			return true
		}
	}
	if kind == "press" && c.footerRow >= 0 && row == c.footerRow &&
		c.footerThinkStart >= 0 && col >= c.footerThinkStart && col <= c.footerThinkEnd {
		c.OpenScreen("thinking")
		return true
	}
	point, line, ok := c.composerPointAt(row, col)
	if !ok {
		return false
	}
	switch kind {
	case "press":
		c.composerSelection = nil
		c.transcriptSelection = nil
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
	return selection.SelectedVisualText(c.composerSelection, c.composerTextLines(), c.composerVisualToLogicalMap())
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
	outcome, err := tuiCopyText(selected, cliutils.CopyOptions{})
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
	c.showCopyToast()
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

// HandleTranscriptMouse 处理对话区上的左键拖选；屏幕坐标是 0 起行列。
// 未移动就松开仍是一次点击，交给 ClickRow 展开/折叠工具面板。
func (c *TUIChat) HandleTranscriptMouse(screenRow, col int, kind string) bool {
	if !c.InputHasFocus() || c.transcriptWindowLen == 0 {
		return false
	}
	offset := screenRow - c.transcriptWindowTop
	if offset < 0 || offset >= c.transcriptWindowLen {
		return false
	}
	row := c.transcriptStart + offset
	if row < 0 || row >= len(c.transcriptPlain) {
		return false
	}
	point := selection.VisualPoint{Row: row, Col: selection.VisualColFromX(c.transcriptPlain[row], col)}
	switch kind {
	case "press":
		c.composerSelection = nil
		c.transcriptSelection = nil
		press := point
		c.transcriptPress = &press
		c.transcriptDragging = false
		c.applyTranscriptClickSelection(row, point)
		return true
	case "drag":
		if c.transcriptPress == nil {
			return false
		}
		if !c.transcriptDragging && *c.transcriptPress == point {
			return true
		}
		c.transcriptDragging = true
		c.transcriptSelection = &selection.ComposerSelectionRange{Anchor: *c.transcriptPress, Focus: point}
		return true
	case "release":
		if c.transcriptPress == nil {
			return false
		}
		dragged := c.transcriptDragging
		c.transcriptPress = nil
		c.transcriptDragging = false
		if !dragged && !c.hasTranscriptSelection() {
			c.ClickRow(screenRow + 1)
			return true
		}
		if os.Getenv("TNT_COPY_ON_SELECT") != "0" {
			c.copyTranscriptSelection(true)
		}
		return true
	}
	return false
}

func (c *TUIChat) hasTranscriptSelection() bool {
	return c.transcriptSelection != nil && !selection.IsCollapsedSelection(*c.transcriptSelection)
}

// applyTranscriptClickSelection 把连续点击同一点变成选词（第 2 次）或选行（第 3 次）。
func (c *TUIChat) applyTranscriptClickSelection(row int, point selection.VisualPoint) {
	now := c.now()
	if !c.transcriptClickAt.IsZero() && now.Sub(c.transcriptClickAt) <= 400*time.Millisecond && c.transcriptClickPoint == point {
		c.transcriptClickCount++
	} else {
		c.transcriptClickCount = 1
	}
	c.transcriptClickAt = now
	c.transcriptClickPoint = point
	if c.transcriptClickCount < 2 || row < 0 || row >= len(c.transcriptPlain) {
		return
	}
	line := c.transcriptPlain[row]
	start, end := 0, len([]rune(line))
	if c.transcriptClickCount == 2 {
		word := selection.WordRangeInLine(line, point.Col)
		start, end = word.Start, word.End
	}
	if end <= start {
		return
	}
	c.transcriptSelection = &selection.ComposerSelectionRange{
		Anchor: selection.VisualPoint{Row: point.Row, Col: start},
		Focus:  selection.VisualPoint{Row: point.Row, Col: end},
	}
}

// selectedTranscriptText 按选区提取对话纯文本；每行是独立逻辑行。
func (c *TUIChat) selectedTranscriptText() string {
	if !c.hasTranscriptSelection() {
		return ""
	}
	mapping := make([][2]int, len(c.transcriptPlain))
	for index := range mapping {
		mapping[index] = [2]int{index, 0}
	}
	return selection.SelectedVisualText(c.transcriptSelection, c.transcriptPlain, mapping)
}

func (c *TUIChat) selectAllTranscript() {
	if len(c.transcriptPlain) == 0 {
		return
	}
	last := len(c.transcriptPlain) - 1
	c.transcriptSelection = &selection.ComposerSelectionRange{
		Anchor: selection.VisualPoint{Row: 0, Col: 0},
		Focus:  selection.VisualPoint{Row: last, Col: len([]rune(c.transcriptPlain[last]))},
	}
}

// tuiCopyText 是剪贴板写入入口，测试可替换。
var tuiCopyText = cliutils.CopyText

// copyTranscriptSelection 把对话选区写入剪贴板并给出状态提示；keepSelection 为 true 时保留高亮。
func (c *TUIChat) copyTranscriptSelection(keepSelection ...bool) {
	keep := len(keepSelection) > 0 && keepSelection[0]
	selected := selection.NormalizeCopiedText(c.selectedTranscriptText())
	if selected == "" {
		c.SetStatusMessage(i18n.T("selection.copyEmpty", nil))
		c.transcriptSelection = nil
		return
	}
	lines := selection.CountCopiedLines(selected)
	if !keep {
		c.transcriptSelection = nil
	}
	outcome, err := tuiCopyText(selected, cliutils.CopyOptions{})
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
	c.showCopyToast()
}

// tuiHighlightTranscriptLine 在已着色行上给选中的码点区间加反显，保留原有颜色序列。
func tuiHighlightTranscriptLine(styled string, sel *selection.VisualLineSelection) string {
	if sel == nil || sel.End <= sel.Start {
		return styled
	}
	var out strings.Builder
	index := 0
	highlighted := false
	inEscape := false
	for _, r := range styled {
		if r == 0x1b {
			inEscape = true
			out.WriteRune(r)
			continue
		}
		if inEscape {
			out.WriteRune(r)
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				inEscape = false
				if highlighted && r == 'm' {
					out.WriteString("\x1b[7m")
				}
			}
			continue
		}
		if index == sel.Start {
			out.WriteString("\x1b[7m")
			highlighted = true
		}
		if index == sel.End && highlighted {
			out.WriteString("\x1b[27m")
			highlighted = false
		}
		out.WriteRune(r)
		index++
	}
	if highlighted {
		out.WriteString("\x1b[27m")
	}
	return out.String()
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
	if key == "jobs" {
		c.OpenScreen("jobs")
		return
	}
	if key == "jump" {
		c.jumpToLatest()
		return
	}
	if strings.HasPrefix(key, "suggest:") {
		index := 0
		for _, r := range strings.TrimPrefix(key, "suggest:") {
			if r >= '0' && r <= '9' {
				index = index*10 + int(r-'0')
			}
		}
		if c.showSkillSearch {
			items := c.skillSuggestions()
			if index >= 0 && index < len(items) {
				c.selectedSkillIndex = index
				c.acceptSkillSuggestion(items[index])
			}
			return
		}
		if c.showFileSearch {
			items := c.atSuggestions()
			if index >= 0 && index < len(items) {
				c.selectedFileIndex = index
				c.acceptAtSuggestion(items[index])
			}
			return
		}
		matches := c.slashPaletteMatches()
		if index >= 0 && index < len(matches) {
			c.SlashSelected = index
			c.slashPaletteAccept(true)
		}
		return
	}
	if strings.HasPrefix(key, "reasoning:") {
		base := strings.TrimPrefix(key, "reasoning:")
		c.ExpandedReasoning[base] = !c.reasoningExpanded(base, base == "streaming")
		return
	}
	c.ExpandedTools[key] = !c.toolExpanded(key)
}

// ---- 右键上下文菜单（ContextMenu 组件接线） ----

// contextMenuItemsFor 按目标表面计算菜单项。
func (c *TUIChat) contextMenuItemsFor(target selection.ContextMenuTarget) []ContextMenuItem {
	if target == selection.ContextMenuTargetComposer {
		return ContextMenuItems(c.hasComposerSelection(), c.InputBuffer != "")
	}
	return ContextMenuItems(c.hasTranscriptSelection(), len(c.transcriptPlain) > 0)
}

// OpenContextMenu 在 (row,col)（0 起终端格）为目标表面打开右键菜单。
func (c *TUIChat) OpenContextMenu(target selection.ContextMenuTarget, row, col int) {
	items := c.contextMenuItemsFor(target)
	selected := selection.FirstEnabledIndex(items)
	view := &ContextMenuView{Row: row + 1, Col: col + 1, Items: items, SelectedIndex: selected}
	menu := &ContextMenu{Menu: view, Rows: c.Props.Rows, Columns: c.Props.Columns}
	menu.OnAction = func(action ContextMenuAction) { c.runContextMenuAction(action) }
	c.contextMenu = &tuiContextMenuState{Row: row, Col: col, Target: target, SelectedIndex: selected, Menu: menu}
}

// CloseContextMenu 关闭右键菜单。
func (c *TUIChat) CloseContextMenu() {
	c.contextMenu = nil
}

// runContextMenuAction 把菜单动作路由到打开菜单的表面并关闭菜单。
func (c *TUIChat) runContextMenuAction(action ContextMenuAction) {
	target := selection.ContextMenuTargetTranscript
	if c.contextMenu != nil {
		target = c.contextMenu.Target
	}
	selection.PerformContextMenuAction(action, target, selection.ContextMenuActionHandlers{
		Copy: func(surface selection.ContextMenuTarget) {
			if surface == selection.ContextMenuTargetComposer {
				c.copyComposerSelection()
				return
			}
			c.copyTranscriptSelection()
		},
		Paste: func() { c.handlePasteClipboard() },
		SelectAll: func(surface selection.ContextMenuTarget) {
			if surface == selection.ContextMenuTargetComposer {
				c.selectAllComposer()
				return
			}
			c.selectAllTranscript()
		},
	})
	c.CloseContextMenu()
}

// HandleRightClick 处理右键按下：有选区时直接复制选区，没有选区才打开菜单或回退到终端粘贴。
func (c *TUIChat) HandleRightClick(row, col int) bool {
	if c.hasComposerSelection() {
		c.copyComposerSelection()
		return true
	}
	if c.hasTranscriptSelection() {
		c.copyTranscriptSelection(true)
		return true
	}
	if ContextMenuEnabled(nil) {
		_, _, onComposer := c.composerPointAt(row, col)
		target := selection.ContextMenuTargetTranscript
		if onComposer {
			target = selection.ContextMenuTargetComposer
		}
		c.OpenContextMenu(target, row, col)
		return true
	}
	c.handlePasteClipboard()
	return true
}

// handleContextMenuKey 在菜单打开时接管按键：Esc 关闭、上下移动、Enter 执行。
func (c *TUIChat) handleContextMenuKey(input string, key lo18Key) bool {
	if c.contextMenu == nil {
		return false
	}
	menu := c.contextMenu
	if key.Escape {
		c.CloseContextMenu()
		return true
	}
	items := menu.Menu.Menu.Items
	switch {
	case key.UpArrow:
		menu.SelectedIndex = selection.MoveMenuIndex(menu.SelectedIndex, -1, items)
		menu.Menu.Menu.SelectedIndex = menu.SelectedIndex
		return true
	case key.DownArrow:
		menu.SelectedIndex = selection.MoveMenuIndex(menu.SelectedIndex, 1, items)
		menu.Menu.Menu.SelectedIndex = menu.SelectedIndex
		return true
	case key.Return:
		if menu.SelectedIndex >= 0 && menu.SelectedIndex < len(items) && items[menu.SelectedIndex].Enabled {
			c.runContextMenuAction(items[menu.SelectedIndex].ID)
			return true
		}
		c.CloseContextMenu()
		return false
	}
	c.CloseContextMenu()
	return false
}

// HandleContextMenuMouse 处理菜单上的鼠标移动（悬停高亮）与点击；
// 坐标是 0 起终端格。
func (c *TUIChat) HandleContextMenuMouse(row, col int, kind string) bool {
	if c.contextMenu == nil || c.contextMenu.Menu == nil {
		return false
	}
	menu := c.contextMenu.Menu
	itemIndex := row - (menu.MenuTop() + 1)
	if itemIndex < 0 || itemIndex >= len(menu.Menu.Items) {
		if kind == "press" {
			c.CloseContextMenu()
			return true
		}
		return false
	}
	switch kind {
	case "move":
		if menu.Menu.Items[itemIndex].Enabled && itemIndex != c.contextMenu.SelectedIndex {
			c.contextMenu.SelectedIndex = itemIndex
			menu.Menu.SelectedIndex = itemIndex
		}
		return true
	case "press":
		return menu.HandleClick(row+1, col+1)
	}
	return false
}

// tuiPrefixVisibleWidth 截取一段可能带 ANSI 样式的文本到给定可见宽度，
// 用于把菜单覆盖在屏幕行上。
func tuiPrefixVisibleWidth(text string, width int) string {
	if width <= 0 {
		return ""
	}
	var out strings.Builder
	used := 0
	inEscape := false
	for _, r := range text {
		if r == 0x1b {
			inEscape = true
			out.WriteRune(r)
			continue
		}
		if inEscape {
			out.WriteRune(r)
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				inEscape = false
			}
			continue
		}
		w := compRunewidth(string(r))
		if used+w > width {
			break
		}
		out.WriteRune(r)
		used += w
	}
	if used < width {
		out.WriteString(strings.Repeat(" ", width-used))
	}
	return out.String()
}

// contextMenuOverlay 把菜单覆盖在屏幕行上（修改并返回 lines）。
func (c *TUIChat) contextMenuOverlay(lines []string) []string {
	if c.contextMenu == nil || c.contextMenu.Menu == nil {
		return lines
	}
	menu := c.contextMenu.Menu
	top := menu.MenuTop()
	left := menu.MenuLeft()
	rendered := strings.Split(menu.Render(), "\n")
	for index, menuLine := range rendered {
		row := top + index
		if row < 0 || row >= len(lines) {
			continue
		}
		lines[row] = tuiPrefixVisibleWidth(lines[row], left) + menuLine
	}
	return lines
}

// HandleSuggestionHover 处理鼠标停在建议面板候选行上：只移动高亮，不提交。
// row 是 0 起屏幕行。
func (c *TUIChat) HandleSuggestionHover(row int) bool {
	if row < 0 || row >= len(c.lastRowMeta) {
		return false
	}
	key := c.lastRowMeta[row]
	if !strings.HasPrefix(key, "suggest:") {
		return false
	}
	index := 0
	for _, r := range strings.TrimPrefix(key, "suggest:") {
		if r >= '0' && r <= '9' {
			index = index*10 + int(r-'0')
		}
	}
	if c.showSkillSearch {
		items := c.skillSuggestions()
		if index < 0 || index >= len(items) {
			return false
		}
		if c.selectedSkillIndex != index {
			c.selectedSkillIndex = index
			return true
		}
		return false
	}
	if c.showFileSearch {
		items := c.atSuggestions()
		if index < 0 || index >= len(items) {
			return false
		}
		if c.selectedFileIndex != index {
			c.selectedFileIndex = index
			return true
		}
		return false
	}
	matches := c.slashPaletteMatches()
	if index < 0 || index >= len(matches) {
		return false
	}
	if c.SlashSelected != index {
		c.SlashSelected = index
		return true
	}
	return false
}

// View 渲染整个界面文本，并记录每行可点击区域。
func (c *TUIChat) View() string {
	c.drainVoiceText()
	c.drainVoiceNotice()
	if c.ActiveScreen() {
		c.lastRowMeta = nil
		c.lastRendered = true
		return padFrameWidth(c.navModel.Render(), c.Props.Columns)
	}
	status := c.statusLines()
	composer := c.composerLines()
	palette := []string(nil)
	if c.InputBuffer != "" && !c.historyNavActive {
		palette = c.slashPaletteLines()
		if len(palette) == 0 || c.showFileSearch {
			palette = c.fileSuggestionLines()
		}
	}

	transcript := c.transcriptContentLines()
	capacity := c.Props.Rows - len(status) - len(composer) - len(palette)
	if !c.following {
		// 回滚时底部多出一行 “Jump to latest” 提示，先把它算进高度预算，
		// 否则整帧超出终端行数会把状态栏和输入区挤出屏幕。
		capacity--
	}
	capacity = maxInt(1, capacity)
	useViewport := uiutils.AlternateScreenEnabled()
	if !useViewport {
		capacity = maxInt(capacity, len(transcript))
	}
	start := c.effectiveStart(len(transcript), capacity)
	if start > 0 && c.bannerFrame > 0 {
		c.bannerFrame = 0
	}
	showJumpHint := !c.following && len(transcript) > capacity

	if !c.transcriptPlainValid {
		plain := make([]string, len(transcript))
		for index, line := range transcript {
			plain[index] = stripANSIForWidth(line.text)
		}
		c.transcriptPlain = plain
		c.transcriptPlainValid = true
	}

	// VirtualTranscript 只挂载视口附近的条目，并复用上一帧量到的高度。
	if c.virtual == nil {
		c.virtual = NewVirtualTranscriptState()
	}
	var selectionRows *SelectionRows
	if c.transcriptSelection != nil {
		firstRow := minInt(c.transcriptSelection.Anchor.Row, c.transcriptSelection.Focus.Row)
		lastRow := maxInt(c.transcriptSelection.Anchor.Row, c.transcriptSelection.Focus.Row)
		selectionRows = &SelectionRows{Start: firstRow, End: lastRow}
	}
	mounted := c.virtual.Render(c.transcriptContentItems(), start, capacity, selectionRows, c.Props.Columns)
	window := mounted.Lines
	windowKeys := mounted.LineKeys
	if len(window) == 0 && len(transcript) > 0 && start < len(transcript) {
		window = nil
		for _, line := range transcript[start:minInt(len(transcript), start+capacity)] {
			window = append(window, line.text)
			windowKeys = append(windowKeys, line.clickKey)
		}
	}
	bar := ""
	barGlyphs := splitLines(bar)

	lines := make([]string, 0, len(window)+len(status)+len(palette)+len(composer)+1)
	meta := make([]string, 0, cap(lines))

	addLine := func(text, clickKey string) {
		lines = append(lines, text)
		meta = append(meta, clickKey)
	}
	c.transcriptWindowTop = len(lines)
	for offset := range window {
		text := window[offset]
		if c.transcriptSelection != nil {
			row := start + offset
			if row < len(c.transcriptPlain) {
				if sel := selection.SelectionOnVisualLine(c.transcriptSelection, row, c.transcriptPlain[row]); sel != nil {
					text = tuiHighlightTranscriptLine(text, sel)
				}
			}
		}
		if offset < len(barGlyphs) {
			text += barGlyphs[offset]
		}
		clickKey := ""
		if offset < len(windowKeys) {
			clickKey = windowKeys[offset]
		}
		addLine(text, clickKey)
	}
	c.transcriptStart = start
	c.transcriptWindowLen = len(window)
	if showJumpHint {
		th := tuiTheme()
		hint := i18n.T("ui.jumpToLatest", nil)
		label := " " + hint + " "
		pad := maxInt(0, (c.Props.Columns-compRunewidth(label))/2)
		addLine(strings.Repeat(" ", pad)+compStyle(label, th.Text.Primary, th.Background.Composer, false, false, false, false, false), "jump")
	}
	// 内容不足一屏时补空行，把输入区压在屏幕底部，不随内容长度上下浮动。
	if useViewport && c.Props.Rows > 0 {
		chrome := len(status) + len(palette) + len(composer)
		for pad := c.Props.Rows - chrome - len(lines); pad > 0; pad-- {
			addLine("", "")
		}
	}
	for _, line := range status {
		addLine(line, "")
	}
	c.paletteRowTop = len(lines)
	c.paletteRowCount = len(palette)
	for index, line := range palette {
		clickKey := ""
		if index < len(c.paletteRowItems) && c.paletteRowItems[index] >= 0 {
			clickKey = "suggest:" + itoa(c.paletteRowItems[index])
		}
		addLine(line, clickKey)
	}
	composerTop := len(lines)
	c.composerTop = composerTop
	if c.modal != nil {
		c.modalTop = composerTop
	}
	skillRowStart := c.composerInputOffset + c.composerInputLineCount
	for index, line := range composer {
		clickKey := ""
		if offset := index - skillRowStart; c.showSkillSearch && offset >= 0 && offset < len(c.paletteRowItems) {
			if c.paletteRowItems[offset] >= 0 {
				clickKey = "suggest:" + itoa(c.paletteRowItems[offset])
			}
		} else if index == len(composer)-1 {
			c.footerRow = composerTop + index
			if c.RunningJobs > 0 {
				clickKey = "jobs"
			}
		}
		addLine(line, clickKey)
	}
	c.composerInputTopRow = composerTop + c.composerInputOffset
	lines = c.contextMenuOverlay(lines)
	if c.copyToast != "" {
		if c.now().Sub(c.copyToastAt) >= time.Second {
			c.copyToast = ""
		} else if len(lines) > 0 {
			lines[0] = c.overlayCopyToast(lines[0])
		}
	}
	c.lastRowMeta = meta
	c.lastRendered = true
	return padFrameWidth(strings.Join(lines, "\n"), c.Props.Columns)
}

// padFrameWidth 把整帧每行用空格补足到终端宽度：Bubble Tea v2 只重绘新帧覆盖到的单元格，
// 行尾短于上一帧时旧内容会留在屏幕上，补满宽度让整行都参与覆盖。
func padFrameWidth(frame string, width int) string {
	if width <= 0 {
		return frame
	}
	lines := strings.Split(frame, "\n")
	for index, line := range lines {
		if visible := ansi.StringWidth(line); visible < width {
			lines[index] = line + strings.Repeat(" ", width-visible)
		}
	}
	return strings.Join(lines, "\n")
}

// turnSummaryKey 是某条历史消息在 turnSummaries 里的键：优先用稳定消息 id，旧消息退回序号。
func turnSummaryKey(item core.ChatHistoryItem, index int) string {
	if item.MessageID != "" {
		return item.MessageID
	}
	return "idx:" + itoa(index)
}

// showCopyToast 在右上角显示短暂的“已复制”提示。
func (c *TUIChat) showCopyToast() {
	c.copyToast = "Copied!"
	if i18n.GetLocale() == i18n.LocaleZhCN {
		c.copyToast = "已复制"
	}
	c.copyToastAt = c.now()
}

func (c *TUIChat) overlayCopyToast(line string) string {
	if c.Props.Columns <= 0 {
		return line
	}
	th := tuiTheme()
	label := " " + c.copyToast + " "
	labelWidth := ansi.StringWidth(label)
	if labelWidth >= c.Props.Columns {
		return line
	}
	leftWidth := c.Props.Columns - labelWidth
	left := ansi.Truncate(line, leftWidth, "")
	if width := ansi.StringWidth(left); width < leftWidth {
		left += strings.Repeat(" ", leftWidth-width)
	}
	return left + compStyle(label, th.Text.Inverse, th.Accent, true, false, false, false, false)
}

// InputHasFocus 报告输入区当前是否接受按键。
func (c *TUIChat) InputHasFocus() bool {
	return c.NavScreen == "" || c.NavScreen == "chat"
}

// ensure the compiler keeps sanitizeTerminalText shared helper referenced.
var _ = sanitizeTerminalText

// ShowDiff 记录差异内容并打开差异查看屏。
func (c *TUIChat) ShowDiff(diffContent string) {
	c.DiffContent = diffContent
	c.OpenScreen("diff")
}

// chatHistoryForScreen 把历史项交给屏幕组件（消息编辑选择器）。
func (c *TUIChat) chatHistoryForScreen() []any {
	items := make([]any, 0, len(c.ChatHistory))
	for _, item := range c.ChatHistory {
		items = append(items, item)
	}
	return items
}

// applyMessageEdit 处理消息编辑选择器的提交结果。
func (c *TUIChat) applyMessageEdit(messageIndex int, newContent string) {
	if messageIndex < 0 || messageIndex >= len(c.ChatHistory) {
		return
	}
	if item, ok := c.ChatHistory[messageIndex].Message.Content.(string); ok {
		_ = item
	}
	c.ChatHistory[messageIndex].Message.Content = newContent
}

// slashCommandItems 把内置与已注册命令转成命令面板条目。
func (c *TUIChat) slashCommandItems() []screens.SlashCommandItem {
	items := make([]screens.SlashCommandItem, 0, len(c.SlashCommands))
	for _, command := range c.SlashCommands {
		items = append(items, screens.SlashCommandItem{Name: command.Name, Description: command.Description})
	}
	return items
}
