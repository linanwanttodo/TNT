// 导航屏幕接线：把 screens 注册表里的渲染结果渲染到 TUIChat，并接上
// 用量面板（/usage）等已在 ui 层落地的屏幕模型。
//
// 来源：extensions/cli/src/ui/screens/registry.tsx 与 AppRoot 的 NavigationContext。
package ui

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/ui/screens"
	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	cliusage "github.com/linanwanttodo/TNT/internal/cli/usage"
	corei18n "github.com/linanwanttodo/TNT/internal/core/i18n"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
	coreusage "github.com/linanwanttodo/TNT/internal/core/usage"
)

// navScreenModel 是导航屏幕视图模型需要实现的最小接口。
type navScreenModel interface {
	Render() string
	HandleKey(input string, key lo18Key)
}

// OpenScreen 打开注册表里的导航屏幕；没有注册渲染函数时保持聊天界面。
func (c *TUIChat) OpenScreen(id string) {
	renderer, ok := screens.ScreenRenderers[screens.ScreenID(id)]
	if !ok || renderer == nil {
		return
	}
	c.restoreScreenMouse()
	selectedModel := c.pendingModelSelect
	c.pendingModelSelect = ""
	view := renderer(screens.ScreenProps{
		CloseCurrentScreen: func() { c.CloseScreen() },
		HandleUserMessage: func(message string) {
			if c.OnSubmit != nil && strings.TrimSpace(message) != "" {
				c.OnSubmit(strings.TrimSpace(message))
			}
		},
		ShowSystemMessage: func(message string) { c.SetStatusMessage(message) },
		OpenScreen:        c.OpenScreen,
		SelectSession: func(sessionID string) {
			c.CloseScreen()
			if c.OnSessionSelect != nil {
				c.OnSessionSelect(sessionID)
			}
		},
		SelectTreeEntry: func(entryID, mode string) {
			c.CloseScreen()
			if c.OnTreeEntry != nil {
				c.OnTreeEntry(entryID, mode)
			}
		},
		Columns:       c.Props.Columns,
		DiffContent:   c.DiffContent,
		ChatHistory:   c.chatHistoryForScreen(),
		EditMessage:   func(messageIndex int, newContent string) { c.applyMessageEdit(messageIndex, newContent) },
		Commands:      c.slashCommandItems(),
		SelectedModel: selectedModel,
		OpenModelScreen: func(selected string) {
			c.pendingModelSelect = selected
			c.OpenScreen(string(screens.ScreenModel))
		},
	})
	model, ok := view.(navScreenModel)
	if !ok || model == nil {
		return
	}
	c.navModel = model
	c.NavScreen = id
	c.following = true
	c.scrollTop = 0
	// 表单向导要能让用户拖选复制输入框文字，期间关掉鼠标捕获。
	if screens.ScreenID(id) == screens.ScreenAddModel && c.mouseCapture {
		c.mouseCapture = false
		c.screenDisabledMouse = true
	}
}

func (c *TUIChat) restoreScreenMouse() {
	if c.screenDisabledMouse {
		c.mouseCapture = true
		c.screenDisabledMouse = false
	}
}

// CloseScreen 关闭当前导航屏幕，回到聊天界面。
func (c *TUIChat) CloseScreen() {
	c.restoreScreenMouse()
	c.NavScreen = ""
	c.navModel = nil
}

// ActiveScreen 报告当前是否有导航屏幕覆盖聊天界面。
func (c *TUIChat) ActiveScreen() bool {
	return c.NavScreen != "" && c.NavScreen != "chat" && c.navModel != nil
}

// HandleScreenMouse 把面板上的鼠标点击交给实现点击处理的导航屏幕。
func (c *TUIChat) HandleScreenMouse(screenRow, col int, kind string) bool {
	if !c.ActiveScreen() {
		return false
	}
	handler, ok := c.navModel.(interface {
		HandleMouse(row, col int, kind string) bool
	})
	if !ok {
		return false
	}
	return handler.HandleMouse(screenRow, col, kind)
}

// usageNavModel 把 UsageScreen 适配成导航屏幕模型。
type usageNavModel struct {
	screen *UsageScreen
}

func (m *usageNavModel) Render() string { return strings.Join(m.screen.Lines(), "\n") }

// navInputKey 把导航按键转换成 composer 使用的 InputKey（树选择器等旧接口）。
func navInputKey(input string, key lo18Key) InputKey {
	converted := InputKey{
		Name:       key.Input,
		Ctrl:       key.Ctrl,
		Alt:        key.Meta,
		Insertable: !key.Ctrl && !key.Meta,
		Sequence:   input,
	}
	switch {
	case key.Escape:
		converted.Name = "escape"
	case key.Return:
		converted.Name = "enter"
	case key.LeftArrow:
		converted.Name = "left"
	case key.RightArrow:
		converted.Name = "right"
	case key.UpArrow:
		converted.Name = "up"
	case key.DownArrow:
		converted.Name = "down"
	case key.Tab:
		converted.Name = "tab"
	case input != "":
		converted.Name = input
	}
	return converted
}

func (m *usageNavModel) HandleKey(input string, key lo18Key) {
	m.screen.HandleKey(input, navInputKey(input, key))
}

func usageSessionLines() []string {
	usage := coresession.GetSessionUsage()
	rows := []string{}
	if usage.CompletionTokens > 0 {
		rows = append(rows, corei18n.T("cost.output", map[string]any{
			"tokens": uiutils.CompactTokenCount(usage.CompletionTokens),
		}))
	}
	if usage.TotalCost > 0 {
		entry := corei18n.T("cost.cost", map[string]any{"amount": uiutils.FormatCostAmount(usage.TotalCost)})
		if usage.UnpricedRequests > 0 {
			entry += corei18n.T("cost.unpriced", map[string]any{"count": usage.UnpricedRequests})
		}
		rows = append(rows, entry)
	}
	if len(rows) == 0 {
		return []string{corei18n.T("cost.none", nil)}
	}
	return rows
}

func newUsageNavModel(props screens.ScreenProps) navScreenModel {
	columns := props.Columns
	screen := NewUsageScreen(UsageScreenOptions{
		OnCancel: props.CloseCurrentScreen,
		Columns: func() int {
			if columns > 0 {
				return columns
			}
			return CurrentTerminalSize().Columns
		},
		LoadPages: func(width int) UsageScreenData {
			summary := coreusage.ReadUsageSummary(coreusage.ReadUsageSummaryOptions{})
			tabs := cliusage.RenderUsageTabs(summary, cliusage.UsageReportOptions{
				Width:     width,
				LedgerDir: coreusage.UsageLedgerDir(),
			})
			return UsageScreenData{Overview: tabs.Overview, Models: tabs.Models, Sessions: tabs.Sessions}
		},
		LoadSession: usageSessionLines,
	})
	return &usageNavModel{screen: screen}
}

func init() {
	screens.ScreenRenderers[screens.ScreenUsage] = func(props screens.ScreenProps) any {
		return newUsageNavModel(props)
	}
}

// reportNavModel 把文本报告放进共享屏幕外壳，支持翻页与 Esc 关闭。
type reportNavModel struct {
	title    string
	lines    []string
	columns  int
	offset   int
	onCancel func()
}

const reportPageRows = 20

func (m *reportNavModel) Render() string {
	columns := m.columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	total := len(m.lines)
	pages := (total + reportPageRows - 1) / reportPageRows
	if pages < 1 {
		pages = 1
	}
	if m.offset > total-1 {
		m.offset = maxInt(0, total-1)
	}
	if m.offset < 0 {
		m.offset = 0
	}
	end := minInt(total, m.offset+reportPageRows)
	body := []string{}
	for _, line := range m.lines[m.offset:end] {
		body = append(body, ScreenDim(line))
	}
	footer := "↑/↓ page · Esc close"
	if pages > 1 {
		page := m.offset/reportPageRows + 1
		footer = "↑/↓ page · Esc close " + itoa(page) + "/" + itoa(pages)
	}
	return strings.Join(RenderScreenShell(ScreenShellProps{
		Title:   m.title,
		Body:    body,
		Footer:  footer,
		Columns: columns,
	}), "\n")
}

func (m *reportNavModel) HandleKey(input string, key lo18Key) {
	switch {
	case key.Escape || input == "q" || (key.Ctrl && input == "c"):
		if m.onCancel != nil {
			m.onCancel()
		}
	case key.DownArrow || input == "j" || key.PageDown:
		if m.offset+reportPageRows < len(m.lines) {
			m.offset += reportPageRows
		}
	case key.UpArrow || input == "k" || key.PageUp:
		if m.offset > 0 {
			m.offset = maxInt(0, m.offset-reportPageRows)
		}
	}
}

// OpenReport 打开文本报告屏（/status、/doctor、/cost、/agents）。
func (c *TUIChat) OpenReport(title, body string) {
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	c.navModel = &reportNavModel{title: title, lines: lines, columns: c.Props.Columns, onCancel: func() { c.CloseScreen() }}
	c.NavScreen = "report"
	c.following = true
	c.scrollTop = 0
}
