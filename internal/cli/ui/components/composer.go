// 停靠区：跳转提示行、状态消息、当前屏幕内容（通常是输入区）、verbose 调试条与状态栏。
//
// 来源：extensions/cli/src/ui/components/Composer.tsx
package components

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

// ComposerProps 是停靠区的属性。
type ComposerProps struct {
	// Following 为 false 时显示跳转提示并暂停跟随尾部。
	Following                    bool
	ContextReadout               string
	SessionStatus                string
	OnJumpToLatest               func()
	StatusMessage                string
	OnShowStatusMessage          func(message string)
	IsScreenActive               func(screen string) bool
	CurrentScreen                string
	Services                     any
	CloseCurrentScreen           func()
	ActivePermissionRequest      *ActivePermissionRequest
	ActiveQuizQuestion           *ActiveQuizQuestion
	ActiveCommandInput           *ActiveCommandInput
	HandleToolPermissionResponse func(requestID string, approved bool, createPolicy, stopStream, forSession *bool)
	HandleQuizAnswer             func(requestID string, answer string, isCustomAnswer bool, answers []coreservices.QuizItemAnswer)
	HandleCommandInputAnswer     func(requestID string, value string)
	HandleCommandInputCancel     func(requestID string)
	HandleUserMessage            func(message string)
	ShowSystemMessage            func(message string)
	IsWaitingForResponse         bool
	IsCompacting                 bool
	QueuedCount                  int
	InputMode                    bool
	HandleInterrupt              func()
	HandleFileAttached           func(filePath, content string)
	IsInputDisabled              bool
	WasInterrupted               bool
	IsRemoteMode                 bool
	RemoteURL                    string
	DiffContent                  string
	ChatHistory                  []core.ChatHistoryItem
	HandleEditMessage            func(messageIndex int, newContent string)
	HandleTreeEntry              func(entryID string, mode string)
	OnShowEditSelector           func()
	OnShowAddModelSelector       func()
	OnOpenPalette                func()
	OnOpenJobs                   func()
	SubagentView                 *SubagentView
	Model                        *ModelStatus
	Columns                      int
	Rows                         int
	SessionSaveWarning           string
	IsVerboseMode                bool
	RunningJobs                  []coreservices.BackgroundJob
	// 渲染与数据注入（对应 TS 里被 mock 的兄弟组件 / store）。
	RenderScreen             func(screen string) string
	RenderUserInput          func() string
	RenderPermissionSelector func() string
	RenderSubagentBreadcrumb func(view SubagentView) string
	LoadTree                 func() *session.SessionTreeView
}

// Composer 是停靠区模型。
type Composer struct {
	Props ComposerProps

	content      *ChatScreenContent
	treeSelector *ui.TreeSelector
	statusBar    *BottomStatusBar
}

// NewComposer 创建停靠区模型。
func NewComposer(props ComposerProps) *Composer {
	composer := &Composer{Props: props}
	if props.CurrentScreen != "chat" {
		composer.statusBar = NewBottomStatusBar(BottomStatusBarProps{
			RemoteURL:          props.RemoteURL,
			IsRemoteMode:       props.IsRemoteMode,
			Model:              props.Model,
			Columns:            props.Columns,
			SessionStatus:      props.SessionStatus,
			OnOpenJobs:         props.OnOpenJobs,
			SessionSaveWarning: props.SessionSaveWarning,
		})
	}
	composer.content = NewChatScreenContent(ChatScreenContentProps{
		ContextReadout:               props.ContextReadout,
		ActivePermissionRequest:      props.ActivePermissionRequest,
		ActiveQuizQuestion:           props.ActiveQuizQuestion,
		ActiveCommandInput:           props.ActiveCommandInput,
		HandleToolPermissionResponse: props.HandleToolPermissionResponse,
		HandleQuizAnswer:             props.HandleQuizAnswer,
		HandleCommandInputAnswer:     props.HandleCommandInputAnswer,
		HandleCommandInputCancel:     props.HandleCommandInputCancel,
		HandleUserMessage:            props.HandleUserMessage,
		IsWaitingForResponse:         props.IsWaitingForResponse,
		IsCompacting:                 props.IsCompacting,
		InputMode:                    props.InputMode,
		HandleInterrupt:              props.HandleInterrupt,
		WasInterrupted:               props.WasInterrupted,
		HandleFileAttached:           props.HandleFileAttached,
		IsInputDisabled:              props.IsInputDisabled,
		IsRemoteMode:                 props.IsRemoteMode,
		OnShowEditSelector:           props.OnShowEditSelector,
		OnOpenPalette:                props.OnOpenPalette,
		SubagentView:                 props.SubagentView,
		RenderUserInput:              props.RenderUserInput,
		RenderPermissionSelector:     props.RenderPermissionSelector,
		RenderSubagentBreadcrumb:     props.RenderSubagentBreadcrumb,
	})
	return composer
}

func (c *Composer) screenName() string {
	if c.Props.CurrentScreen != "" {
		return c.Props.CurrentScreen
	}
	return "chat"
}

// isTreeScreen 判断当前屏幕是否为会话树。
func (c *Composer) isTreeScreen() bool {
	if c.screenName() == "tree" {
		return true
	}
	return c.Props.IsScreenActive != nil && c.Props.IsScreenActive("tree")
}

func (c *Composer) ensureTreeSelector() *ui.TreeSelector {
	if c.treeSelector != nil {
		return c.treeSelector
	}
	if !c.isTreeScreen() {
		return nil
	}
	loadTree := c.Props.LoadTree
	if loadTree == nil {
		loadTree = func() *session.SessionTreeView {
			return session.SessionStoreSingleton.ReadTree(session.GetCurrentSessionID())
		}
	}
	rows := c.Props.Rows
	if rows <= 0 {
		rows = 24
	}
	columns := c.Props.Columns
	if columns <= 0 {
		columns = 80
	}
	c.treeSelector = ui.NewTreeSelector(ui.TreeSelectorOptions{
		LoadTree: loadTree,
		OnExit:   c.Props.CloseCurrentScreen,
		OnSelect: func(entryID string, mode ui.BranchMove) {
			if c.Props.HandleTreeEntry != nil {
				c.Props.HandleTreeEntry(entryID, string(mode))
			}
		},
		TerminalRows:    rows,
		TerminalColumns: columns,
	})
	return c.treeSelector
}

// TreeSelector 返回当前会话树选择器（测试用）。
func (c *Composer) TreeSelector() *ui.TreeSelector { return c.ensureTreeSelector() }

// ChatContent 返回聊天屏内容模型（测试用）。
func (c *Composer) ChatContent() *ChatScreenContent { return c.content }

// HandleKey 把按键交给当前屏幕；返回是否消费。
func (c *Composer) HandleKey(input string, key Key) bool {
	if c.isTreeScreen() {
		selector := c.ensureTreeSelector()
		if selector == nil {
			return false
		}
		name := ""
		switch {
		case key.Return:
			name = "enter"
		case key.Escape:
			name = "escape"
		case key.UpArrow:
			name = "up"
		case key.DownArrow:
			name = "down"
		}
		return selector.HandleKey(input, ui.InputKey{Name: name, Shift: key.Shift, Alt: key.Meta, Ctrl: key.Ctrl})
	}
	if c.content != nil {
		return c.content.HandleKey(input, key)
	}
	return false
}

// HandleClick 处理一次左键点击（1-based 终端行列）；跳转提示行是第 1 行。
func (c *Composer) HandleClick(row, col int) bool {
	if row != 1 {
		return false
	}
	if !c.Props.Following {
		if c.Props.OnJumpToLatest != nil {
			c.Props.OnJumpToLatest()
		}
		return true
	}
	return false
}

func (c *Composer) renderScreen() string {
	if c.Props.RenderScreen != nil {
		return c.Props.RenderScreen(c.screenName())
	}
	if c.isTreeScreen() {
		selector := c.ensureTreeSelector()
		if selector == nil {
			return ""
		}
		return strings.Join(selector.Lines(), "\n")
	}
	if c.content != nil {
		return c.content.Render()
	}
	return ""
}

// Render 渲染停靠区文本。
func (c *Composer) Render() string {
	theme := compDefaultTheme
	columns := c.Props.Columns
	if columns <= 0 {
		columns = 80
	}
	lines := make([]string, 0, 8)

	// The row is always allocated, so showing the hint cannot move the
	// composer by a row and restart the layout.
	hint := " "
	if !c.Props.Following {
		hint = i18n.T("ui.jumpToLatest", nil)
	}
	pad := (columns - compRunewidth(hint)) / 2
	if pad < 0 {
		pad = 0
	}
	lines = append(lines, strings.Repeat(" ", pad)+compStyle(hint, theme.Accent, "", false, false, false, false, false))

	if c.Props.StatusMessage != "" {
		lines = append(lines, " "+compStyle(c.Props.StatusMessage, "green", "", false, false, false, false, false)+" ")
	}
	if screen := c.renderScreen(); screen != "" {
		lines = append(lines, strings.Split(screen, "\n")...)
	}
	if c.Props.IsVerboseMode && !c.Props.IsRemoteMode {
		debug := RenderResourceDebugBar(ResourceDebugBarProps{Visible: c.screenName() == "chat"})
		if debug != "" {
			lines = append(lines, debug)
		}
	}
	// 聊天屏的输入区自带页脚行（模式、目录、模型）；其余屏幕才显示状态栏。
	if c.screenName() != "chat" && c.statusBar != nil {
		lines = append(lines, c.statusBar.Render())
	}
	return strings.Join(lines, "\n")
}
