// 右键上下文菜单：复制、粘贴、全选。定位在点击格附近，按终端尺寸夹紧。
//
// 来源：extensions/cli/src/ui/components/ContextMenu.tsx
package ui

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/ui/selection"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// ContextMenuAction 是菜单动作（复用 selection 包的类型与常量）。
type ContextMenuAction = selection.ContextMenuAction

const (
	ContextMenuActionCopy      = selection.ContextMenuCopy
	ContextMenuActionPaste     = selection.ContextMenuPaste
	ContextMenuActionSelectAll = selection.ContextMenuSelectAll
)

// ContextMenuLabelKey 是菜单项的文案 key。
type ContextMenuLabelKey = selection.ContextMenuLabelKey

// ContextMenuItem 是一个菜单项。
type ContextMenuItem = selection.ContextMenuItem

// ContextMenuItems 生成菜单项（对应 selection/contextMenu.ts 的 contextMenuItems）。
func ContextMenuItems(hasSelection, targetHasText bool) []ContextMenuItem {
	return selection.ContextMenuItems(selection.ContextMenuAvailability{
		HasSelection:  hasSelection,
		TargetHasText: targetHasText,
	})
}

// ContextMenuEnabled 报告右键菜单是否启用（TNT_RIGHT_CLICK_MENU=0 关闭）。
func ContextMenuEnabled(env map[string]string) bool {
	return selection.ContextMenuEnabled(env)
}

// ContextMenuView 是当前菜单状态：位置、项目与高亮项。
type ContextMenuView struct {
	Row           int
	Col           int
	Items         []ContextMenuItem
	SelectedIndex int
}

// ContextMenu 是菜单模型。
type ContextMenu struct {
	Menu     *ContextMenuView
	Rows     int
	Columns  int
	OnAction func(action ContextMenuAction)
}

// MenuWidth 计算菜单宽度。
func (m *ContextMenu) MenuWidth() int {
	if m.Menu == nil {
		return 0
	}
	width := 12
	for _, item := range m.Menu.Items {
		if l := compRuneLen(i18n.T(string(item.LabelKey), nil)) + 4; l > width {
			width = l
		}
	}
	columns := m.Columns
	if columns <= 0 {
		columns = 80
	}
	if width > columns {
		width = columns
	}
	return width
}

// MenuTop 返回夹紧后的上边距（0-based）。
func (m *ContextMenu) MenuTop() int {
	if m.Menu == nil {
		return 0
	}
	rows := m.Rows
	if rows <= 0 {
		rows = 24
	}
	height := len(m.Menu.Items) + 2
	top := m.Menu.Row - 1
	if top > rows-height {
		top = rows - height
	}
	if top < 0 {
		top = 0
	}
	return top
}

// MenuLeft 返回夹紧后的左边距（0-based）。
func (m *ContextMenu) MenuLeft() int {
	if m.Menu == nil {
		return 0
	}
	columns := m.Columns
	if columns <= 0 {
		columns = 80
	}
	left := m.Menu.Col - 1
	if max := columns - m.MenuWidth(); left > max {
		left = max
	}
	if left < 0 {
		left = 0
	}
	return left
}

// Render 渲染菜单文本（含边框）；菜单为空时返回空串。
func (m *ContextMenu) Render() string {
	if m.Menu == nil {
		return ""
	}
	width := m.MenuWidth()
	inner := width - 2
	if inner < 0 {
		inner = 0
	}
	lines := make([]string, 0, len(m.Menu.Items)+2)
	lines = append(lines, "╭"+strings.Repeat("─", inner)+"╮")
	for index, item := range m.Menu.Items {
		label := compTruncateWidth(i18n.T(string(item.LabelKey), nil), inner-2)
		pad := inner - 2 - compRunewidth(label)
		if pad < 0 {
			pad = 0
		}
		selected := index == m.Menu.SelectedIndex
		color := tuiTheme().Text.Primary
		if !item.Enabled {
			color = tuiTheme().Text.Subtle
		} else if selected {
			color = tuiTheme().Text.Inverse
		}
		bg := ""
		if selected && item.Enabled {
			bg = tuiTheme().Text.Primary
		}
		cell := " " + label + strings.Repeat(" ", pad) + " "
		lines = append(lines, "│"+compStyle(cell, color, bg, false, false, false, false, false)+"│")
	}
	lines = append(lines, "╰"+strings.Repeat("─", inner)+"╯")
	return strings.Join(lines, "\n")
}

// HandleClick 处理一次左键点击（1-based 终端行列），命中启用的菜单项时触发动作。
func (m *ContextMenu) HandleClick(row, col int) bool {
	if m.Menu == nil {
		return false
	}
	top := m.MenuTop()
	left := m.MenuLeft()
	width := m.MenuWidth()
	y := row - 1
	x := col - 1
	// 边框占一行，项目从 top+1 开始。
	itemIndex := y - (top + 1)
	if itemIndex < 0 || itemIndex >= len(m.Menu.Items) {
		return false
	}
	if x < left || x >= left+width {
		return false
	}
	item := m.Menu.Items[itemIndex]
	if !item.Enabled {
		return false
	}
	if m.OnAction != nil {
		m.OnAction(item.ID)
	}
	return true
}
