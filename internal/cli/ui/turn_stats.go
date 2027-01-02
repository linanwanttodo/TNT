// 流式实时速度/用量与本轮结束后的灰色统计行（仅界面展示，不写入聊天历史）。
//
// 本轮数字取自会话用量在回合开始时的增量；流式过程中没有 provider 用量时，
// 用已输出文本估算 token，并按已经过的时间计算速度。
package ui

import (
	"fmt"
	"strings"

	corecontext "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// FormatTokenAbbrev 缩写 token 数：`320`、`12.4k`、`1.2M`。
func FormatTokenAbbrev(count int) string {
	if count < 1000 {
		return fmt.Sprintf("%d", count)
	}
	if count < 1_000_000 {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(count)/1000), ".0") + "k"
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(count)/1_000_000), ".0") + "M"
}

// FormatTokenArrows 把本轮输入/输出 token 格式化成 `↑ 12.4k ↓ 320`。
func FormatTokenArrows(input, output int) string {
	parts := make([]string, 0, 2)
	if input > 0 {
		parts = append(parts, "↑ "+FormatTokenAbbrev(input))
	}
	if output > 0 {
		parts = append(parts, "↓ "+FormatTokenAbbrev(output))
	}
	return strings.Join(parts, " ")
}

func turnStatsDelta(current, base int) int {
	if current < base {
		return 0
	}
	return current - base
}

// UpdateTurnStats 在每次状态同步时刷新流式速度，并在回合结束时生成汇总行。
func (c *TUIChat) UpdateTurnStats() {
	now := c.now()
	usage := session.GetSessionUsage()
	if c.IsWaitingForResponse {
		if !c.turnStatsActive {
			c.turnStatsActive = true
			c.turnStatsBaseIn = usage.PromptTokens
			c.turnStatsBaseOut = usage.CompletionTokens
			c.turnStatsHistory = len(c.ChatHistory)
			c.turnStatsStart = c.ResponseStartTime
			if c.turnStatsStart.IsZero() {
				c.turnStatsStart = now
			}
			c.TurnSummary = ""
		}
		input := turnStatsDelta(usage.PromptTokens, c.turnStatsBaseIn)
		output := turnStatsDelta(usage.CompletionTokens, c.turnStatsBaseOut)
		if streamed := transcriptStreamingTokens(c.StreamingText, c.StreamingReasoning); streamed > output {
			output = streamed
		}
		c.StreamInputTokens = input
		c.StreamOutputTokens = output
		if elapsed := now.Sub(c.turnStatsStart).Seconds(); elapsed > 0 && output > 0 {
			c.StreamTokenRate = float64(output) / elapsed
		} else {
			c.StreamTokenRate = 0
		}
		return
	}
	if !c.turnStatsActive {
		return
	}
	c.turnStatsActive = false
	c.StreamTokenRate = 0
	input := turnStatsDelta(usage.PromptTokens, c.turnStatsBaseIn)
	// 多轮工具调用时累计 input 会把每轮重复的历史相加；展示最近一次请求的上下文大小。
	if id := session.GetCurrentSessionID(); id != "" {
		if snapshot := corecontext.GetContextUsage(&id); snapshot != nil {
			if snapshot.MeasuredPromptTokens != nil && *snapshot.MeasuredPromptTokens > 0 {
				input = *snapshot.MeasuredPromptTokens
			} else if snapshot.Used > 0 {
				input = snapshot.Used
			}
		}
	}
	output := turnStatsDelta(usage.CompletionTokens, c.turnStatsBaseOut)
	if input+output == 0 {
		c.TurnSummary = ""
		return
	}
	tools := 0
	start := c.turnStatsHistory
	if start > len(c.ChatHistory) {
		start = len(c.ChatHistory)
	}
	for _, item := range c.ChatHistory[start:] {
		tools += len(item.ToolCallStates)
	}
	elapsedMs := now.Sub(c.turnStatsStart).Milliseconds()
	if elapsedMs < 0 {
		elapsedMs = 0
	}
	parts := []string{util.FormatThinkingDuration(elapsedMs, string(i18n.GetLocale()))}
	if seconds := float64(elapsedMs) / 1000; seconds > 0 && output > 0 {
		parts = append(parts, fmt.Sprintf("%.1f tok/s", float64(output)/seconds))
	}
	parts = append(parts, now.Format("15:04:05"))
	parts = append(parts, fmt.Sprintf("%d %s", tools, i18n.T("status.tools", nil)))
	if tokens := FormatTokenArrows(input, output); tokens != "" {
		parts = append(parts, tokens)
	}
	c.TurnSummary = strings.Join(parts, " · ")
	for index := len(c.ChatHistory) - 1; index >= 0; index-- {
		item := c.ChatHistory[index]
		if item.Hidden || item.Message.Role != "assistant" {
			continue
		}
		if c.turnSummaries == nil {
			c.turnSummaries = map[string]string{}
		}
		c.turnSummaries[turnSummaryKey(item, index)] = c.TurnSummary
		break
	}
}
