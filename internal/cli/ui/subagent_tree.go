// 子代理树的行文本与折叠规则：状态可见性、工具/token 计数、紧凑 token 格式、
// 显示宽度与截断，以及从子会话历史推导用量。
//
// 来源：extensions/cli/src/ui/subagentTree.ts
package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	core "github.com/linanwanttodo/TNT/internal/core"
)

var resultGutter = ClaudeGlyphs("").ResultGutter

// SubagentTreeStatus 是子代理在 composer 树中的状态。
type SubagentTreeStatus string

const (
	SubagentStatusRunning      SubagentTreeStatus = "running"
	SubagentStatusWaitingInput SubagentTreeStatus = "waiting_input"
	SubagentStatusDone         SubagentTreeStatus = "done"
	SubagentStatusFailed       SubagentTreeStatus = "failed"
	SubagentStatusCancelled    SubagentTreeStatus = "cancelled"
	SubagentStatusBackground   SubagentTreeStatus = "background"
)

// SubagentTreeEntry 是树中的一行。
type SubagentTreeEntry struct {
	ID          string
	AgentType   string
	Description string
	Status      SubagentTreeStatus
	// ToolUses 是子 transcript 里的工具调用数；未知时为 nil。
	ToolUses *int
	// Tokens 是最新输入加累计输出 token；未知时为 nil。
	Tokens *int
	// LastToolInfo 是子代理当前运行的工具名。
	LastToolInfo string
	// Error 是 status 为 failed 时的失败信息。
	Error      string
	StartedAt  int64
	FinishedAt *int64
}

// DefaultCollapseAfterMs 是回合先结束时，已完成代理保持可见的时长（毫秒）。
const DefaultCollapseAfterMs int64 = 5000

// TreeRowPrefix 返回代理行前的 trunk：最后一个兄弟闭合分支。
func TreeRowPrefix(isLast bool) string {
	if isLast {
		return "└─ "
	}
	return "├─ "
}

// TreeContinuationPrefix 返回代理行下方的延续前缀：前导三列让结果引导符
// 正好对齐徽章第一个字符；非末兄弟画竖线让分支连成一体。
func TreeContinuationPrefix(isLast bool) string {
	if isLast {
		return "   " + resultGutter + "  "
	}
	return "│  " + resultGutter + "  "
}

// SubagentTreeView 是可见行与折叠行的拆分。
type SubagentTreeView struct {
	Visible   []SubagentTreeEntry
	Collapsed []SubagentTreeEntry
}

// SubagentTreeOptions 控制折叠窗口。
type SubagentTreeOptions struct {
	Now             int64
	Active          bool
	CollapseAfterMs *int64
}

// SelectSubagentTreeEntries 把代理拆成仍值得绘制的行与折叠行。
// 运行中与后台代理始终可见；已完成的代理只在回合活动且完成时间足够近时可见。
func SelectSubagentTreeEntries(entries []SubagentTreeEntry, options SubagentTreeOptions) SubagentTreeView {
	collapseAfterMs := DefaultCollapseAfterMs
	if options.CollapseAfterMs != nil {
		collapseAfterMs = *options.CollapseAfterMs
	}
	visible := []SubagentTreeEntry{}
	collapsed := []SubagentTreeEntry{}

	for _, entry := range entries {
		switch entry.Status {
		case SubagentStatusRunning, SubagentStatusWaitingInput, SubagentStatusBackground:
			visible = append(visible, entry)
			continue
		}
		finishedAt := entry.StartedAt
		if entry.FinishedAt != nil {
			finishedAt = *entry.FinishedAt
		}
		recent := options.Now-finishedAt < collapseAfterMs
		if options.Active && recent {
			visible = append(visible, entry)
		} else {
			collapsed = append(collapsed, entry)
		}
	}
	return SubagentTreeView{Visible: visible, Collapsed: collapsed}
}

// SubagentRowLabels 是计数后缀的文案函数。
type SubagentRowLabels struct {
	ToolUses func(count int) string
	Tokens   func(count int) string
}

// ComposeSubagentCounts 返回 " · N tool uses · N tokens" 后缀。
// 两个计数都未知或代理在后台时返回空串。
func ComposeSubagentCounts(entry SubagentTreeEntry, labels SubagentRowLabels) string {
	if entry.Status == SubagentStatusBackground {
		return ""
	}
	parts := []string{}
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

// ComposeSubagentRowText 返回 trunk 之后的正文：徽章文本、可选括号描述、
// 已知计数的 " · N tool uses · N tokens"。
func ComposeSubagentRowText(entry SubagentTreeEntry, labels SubagentRowLabels) string {
	text := entry.AgentType
	if entry.Description != "" {
		text += " (" + entry.Description + ")"
	}
	return text + ComposeSubagentCounts(entry, labels)
}

// FormatTokenCount 紧凑格式化 token 数：千以下原样，千/百万/十亿保留一位小数，
// 去掉结尾的 .0（1k、1.2k、3m）。
func FormatTokenCount(count float64) string {
	if math.IsNaN(count) || math.IsInf(count, 0) || count <= 0 {
		return "0"
	}
	if count < 1000 {
		return strconv.FormatInt(int64(count), 10)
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
		if count >= unit.size {
			value := fmt.Sprintf("%.1f", count/unit.size)
			value = strings.TrimSuffix(value, ".0")
			return value + unit.suffix
		}
	}
	return strconv.FormatInt(int64(count), 10)
}

var wideRanges = [][2]rune{
	{0x1100, 0x115f},
	{0x2e80, 0xa4cf},
	{0xac00, 0xd7a3},
	{0xf900, 0xfaff},
	{0xfe30, 0xfe6f},
	{0xff00, 0xff60},
	{0xffe0, 0xffe6},
	{0x1f300, 0x1faff},
	{0x20000, 0x3fffd},
}

func isWideRune(codePoint rune) bool {
	for _, r := range wideRanges {
		if codePoint >= r[0] && codePoint <= r[1] {
			return true
		}
	}
	return false
}

// DisplayWidth 返回字符串占用的终端列数，CJK 与 emoji 计 2。
func DisplayWidth(text string) int {
	width := 0
	for _, char := range text {
		if isWideRune(char) {
			width += 2
		} else {
			width++
		}
	}
	return width
}

// TruncateToWidth 按列预算截断文本（无省略号，不切半双宽字符）。
func TruncateToWidth(text string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if DisplayWidth(text) <= maxWidth {
		return text
	}
	var clipped strings.Builder
	width := 0
	for _, char := range text {
		charWidth := 1
		if isWideRune(char) {
			charWidth = 2
		}
		if width+charWidth > maxWidth {
			break
		}
		clipped.WriteRune(char)
		width += charWidth
	}
	return clipped.String()
}

// SubagentUsage 是子代理用量统计。
type SubagentUsage struct {
	ToolUses int
	// Tokens 为 nil 表示子 transcript 没有任何用量。
	Tokens *int
}

// DeriveSubagentUsage 从保存的子 transcript 统计用量：
// 每个 assistant 回合携带工具调用；输入 token 是累计上下文，
// 因此取最新 prompt 加上累计 completion，与参考实现的进度计数一致。
func DeriveSubagentUsage(history []core.ChatHistoryItem) SubagentUsage {
	toolUses := 0
	latestPromptTokens := 0
	completionTokens := 0
	sawUsage := false

	for _, item := range history {
		message := item.Message
		if message.Role != "assistant" {
			continue
		}
		// TS 的 `toolCalls?.length ?? toolCallStates?.length ?? 0`：
		// 空切片仍是“已提供”，只有缺失（nil）才回退。
		if message.ToolCalls != nil {
			toolUses += len(message.ToolCalls)
		} else {
			toolUses += len(item.ToolCallStates)
		}
		if message.Usage != nil {
			sawUsage = true
			latestPromptTokens = message.Usage.PromptTokens
			completionTokens += message.Usage.CompletionTokens
		}
	}

	var tokens *int
	if sawUsage {
		total := latestPromptTokens + completionTokens
		tokens = &total
	}
	return SubagentUsage{ToolUses: toolUses, Tokens: tokens}
}
