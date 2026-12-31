// 委托代理树：每个子代理一行徽标与工具/token 计数，下方一行结果状态；
// 结束的代理到时或父回合结束后折叠成一行汇总。
//
// 来源：extensions/cli/src/ui/components/SubagentTree.tsx
package components

import (
	"math"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// paddingLeft(3) + `├─ ` (3)，徽标前的列数。
const c192GutterColumns = 6

// 续行前缀比树前缀多三列。
const c192ContinuationIndent = 3

// DefaultCollapseAfterMs 是回合结束时已结束代理仍保留的时长。
const DefaultCollapseAfterMs = 5000

const c192ResultGutter = "⎿"

// SubagentTreeEntry 是树里一个子代理的状态。
type SubagentTreeEntry struct {
	ID           string
	AgentType    string
	Description  string
	Status       string // running | waiting_input | done | failed | cancelled | background
	ToolUses     *int
	Tokens       *int
	LastToolInfo string
	Error        string
	StartedAt    int64
	FinishedAt   *int64
}

// SubagentRowLabels 是计数文案生成器。
type SubagentRowLabels struct {
	ToolUses func(count int) string
	Tokens   func(count int) string
}

// SubagentTreeProps 是代理树的输入。
type SubagentTreeProps struct {
	Entries         []SubagentTreeEntry
	Active          *bool
	CollapseAfterMs *int
	Now             func() int64
	Columns         int
	SelectedID      *string
	OnOpen          func(entry SubagentTreeEntry)
}

// TreeRowPrefix 返回代理行前的树枝前缀。
func TreeRowPrefix(isLast bool) string {
	if isLast {
		return "└─ "
	}
	return "├─ "
}

// TreeContinuationPrefix 返回代理行下的结果续行前缀。
func TreeContinuationPrefix(isLast bool) string {
	if isLast {
		return "   " + c192ResultGutter + "  "
	}
	return "│  " + c192ResultGutter + "  "
}

// SubagentTreeView 是可见行与折叠汇总的切分结果。
type SubagentTreeView struct {
	Visible   []SubagentTreeEntry
	Collapsed []SubagentTreeEntry
}

// SelectSubagentTreeEntries 把代理分成仍绘制行与折叠汇总行。
func SelectSubagentTreeEntries(entries []SubagentTreeEntry, now int64, active bool, collapseAfterMs int) SubagentTreeView {
	if collapseAfterMs <= 0 {
		collapseAfterMs = DefaultCollapseAfterMs
	}
	var visible, collapsed []SubagentTreeEntry
	for _, entry := range entries {
		if entry.Status == "running" || entry.Status == "waiting_input" || entry.Status == "background" {
			visible = append(visible, entry)
			continue
		}
		finishedAt := entry.StartedAt
		if entry.FinishedAt != nil {
			finishedAt = *entry.FinishedAt
		}
		recent := now-finishedAt < int64(collapseAfterMs)
		if active && recent {
			visible = append(visible, entry)
		} else {
			collapsed = append(collapsed, entry)
		}
	}
	return SubagentTreeView{Visible: visible, Collapsed: collapsed}
}

// ComposeSubagentCounts 返回 ` · N tool uses · N tokens` 后缀；后台代理不显示计数。
func ComposeSubagentCounts(entry SubagentTreeEntry, labels SubagentRowLabels) string {
	if entry.Status == "background" {
		return ""
	}
	parts := make([]string, 0, 2)
	if entry.ToolUses != nil {
		parts = append(parts, labels.ToolUses(*entry.ToolUses))
	}
	if entry.Tokens != nil {
		parts = append(parts, labels.Tokens(*entry.Tokens))
	}
	if len(parts) == 0 {
		return ""
	}
	return " · " + strings.Join(parts, " · ")
}

// ComposeSubagentRowText 返回树枝后的行正文：徽标、可选描述与计数。
func ComposeSubagentRowText(entry SubagentTreeEntry, labels SubagentRowLabels) string {
	text := entry.AgentType
	if entry.Description != "" {
		text += " (" + entry.Description + ")"
	}
	return text + ComposeSubagentCounts(entry, labels)
}

// FormatTokenCount 紧凑 token 计数：1k、1.2k、3m，去掉尾随 .0。
func FormatTokenCount(count int) string {
	if count <= 0 {
		return "0"
	}
	if count < 1000 {
		return strconv.Itoa(count)
	}
	units := []struct {
		size   float64
		suffix string
	}{
		{1_000_000_000, "b"},
		{1_000_000, "m"},
		{1_000, "k"},
	}
	for _, unit := range units {
		if float64(count) >= unit.size {
			value := math.Round(float64(count)/unit.size*10) / 10
			text := strconv.FormatFloat(value, 'f', 1, 64)
			text = strings.TrimSuffix(text, ".0")
			return text + unit.suffix
		}
	}
	return strconv.Itoa(count)
}

func subagentRowLabels() SubagentRowLabels {
	return SubagentRowLabels{
		ToolUses: func(count int) string {
			if count == 1 {
				return i18n.T("subagent.tree.toolUseOne", map[string]any{"count": count})
			}
			return i18n.T("subagent.tree.toolUses", map[string]any{"count": count})
		},
		Tokens: func(count int) string {
			return i18n.T("subagent.tree.tokens", map[string]any{"count": FormatTokenCount(count)})
		},
	}
}

// SubagentStatusText 返回结果 gutter 后的一行状态文本。
func SubagentStatusText(entry SubagentTreeEntry) string {
	switch entry.Status {
	case "running":
		if entry.LastToolInfo != "" {
			return entry.LastToolInfo
		}
		return i18n.T("subagent.tree.initializing", nil)
	case "waiting_input":
		if entry.LastToolInfo != "" {
			return entry.LastToolInfo
		}
		return i18n.T("subagent.tree.waitingInput", nil)
	case "done":
		return i18n.T("subagent.tree.done", nil)
	case "cancelled":
		return i18n.T("subagent.tree.cancelled", nil)
	case "failed":
		if entry.Error != "" {
			return i18n.T("subagent.tree.failed", nil) + ": " + entry.Error
		}
		return i18n.T("subagent.tree.failed", nil)
	case "background":
		return i18n.T("subagent.tree.background", nil)
	}
	return ""
}

// SubagentSummaryText 返回替代折叠代理的一行汇总。
func SubagentSummaryText(collapsed []SubagentTreeEntry) string {
	failed := 0
	for _, entry := range collapsed {
		if entry.Status == "failed" {
			failed++
		}
	}
	var base string
	if len(collapsed) == 1 {
		base = i18n.T("subagent.tree.finishedOne", nil)
	} else {
		base = i18n.T("subagent.tree.finishedMany", map[string]any{"count": len(collapsed)})
	}
	if failed > 0 {
		return base + " · " + i18n.T("subagent.tree.failedCount", map[string]any{"count": failed})
	}
	return base
}

// RenderSubagentTree 渲染代理树文本行；无可见行时返回 nil。
func RenderSubagentTree(props SubagentTreeProps) []string {
	if len(props.Entries) == 0 {
		return nil
	}
	active := true
	if props.Active != nil {
		active = *props.Active
	}
	width := props.Columns
	if width <= 0 {
		width = CurrentTerminalSize().Columns
	}
	available := width - c192GutterColumns
	if available < 1 {
		available = 1
	}
	statusWidth := available - c192ContinuationIndent
	if statusWidth < 1 {
		statusWidth = 1
	}
	currentTime := int64(0)
	if props.Now != nil {
		currentTime = props.Now()
	}
	collapseAfter := DefaultCollapseAfterMs
	if props.CollapseAfterMs != nil {
		collapseAfter = *props.CollapseAfterMs
	}
	view := SelectSubagentTreeEntries(props.Entries, currentTime, active, collapseAfter)
	if len(view.Visible) == 0 && len(view.Collapsed) == 0 {
		return nil
	}
	labels := subagentRowLabels()
	lines := make([]string, 0, len(view.Visible)*2+2)
	for index, entry := range view.Visible {
		isLast := index == len(view.Visible)-1
		plainText := uiutils.SanitizeTerminalText(ComposeSubagentRowText(entry, labels))
		overflow := ui.DisplayWidth(plainText) > available
		status := ui.TruncateToWidth(uiutils.SanitizeTerminalText(SubagentStatusText(entry)), statusWidth)
		counts := ComposeSubagentCounts(entry, labels)
		prefix := "   " + TreeRowPrefix(isLast)
		if overflow {
			lines = append(lines, prefix+ui.TruncateToWidth(plainText, available))
		} else {
			row := uiutils.SanitizeTerminalText(entry.AgentType)
			if entry.Description != "" {
				row += " (" + uiutils.SanitizeTerminalText(entry.Description) + ")"
			}
			row += counts
			lines = append(lines, prefix+row)
		}
		lines = append(lines, "   "+TreeContinuationPrefix(isLast)+status)
	}
	if len(view.Collapsed) > 0 {
		lines = append(lines, "   "+ui.TruncateToWidth(SubagentSummaryText(view.Collapsed), available))
	}
	lines = append(lines, "   "+ui.TruncateToWidth(i18n.T("subagent.barHint", nil), available))
	return lines
}
