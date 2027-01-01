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
		Columns:     c.Props.Columns,
		DiffContent: c.DiffContent,
		ChatHistory: c.chatHistoryForScreen(),
		EditMessage: func(messageIndex int, newContent string) { c.applyMessageEdit(messageIndex, newContent) },
		Commands:    c.slashCommandItems(),
	})
	model, ok := view.(navScreenModel)
	if !ok || model == nil {
		return
	}
	c.navModel = model
	c.NavScreen = id
	c.following = true
	c.scrollTop = 0
}

// CloseScreen 关闭当前导航屏幕，回到聊天界面。
func (c *TUIChat) CloseScreen() {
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
	screen := NewUsageScreen(UsageScreenOptions{
		OnCancel: props.CloseCurrentScreen,
		Columns:  func() int { return 100 },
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
