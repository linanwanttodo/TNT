// 上下文预算提示：根据 provider 上报的上一次请求 prompt tokens 判断剩余窗口，
// 下降到阈值时在下一个工具结果里附一条提醒，每次下降只提醒一次。
//
// 来源：core/loop/contextBudget.ts
package loop

import (
	"fmt"
	"math"
	"strconv"

	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// ContextBudgetFraction 剩余窗口低于窗口的这一比例时发出提示。
// 一次下降一条就够：目的是让模型把当前步骤收尾，而不是盯着计数器。
const ContextBudgetFraction = 0.2

// ContextBudgetTracker 记录上一次请求的 prompt tokens 并决定是否提醒。
type ContextBudgetTracker struct {
	lastPromptTokens *int
	warned           bool
}

// RecordRequest 记录 provider 上报的请求大小；非正数或缺失忽略。
func (t *ContextBudgetTracker) RecordRequest(promptTokens *int) {
	if promptTokens != nil && *promptTokens > 0 {
		v := *promptTokens
		t.lastPromptTokens = &v
	}
}

// Reminder 返回附在下一个工具结果后的提示；窗口未知或没有上报时返回 nil。
// 窗口恢复（通常是压缩）后重置提醒状态，下次再下降还能提醒。
func (t *ContextBudgetTracker) Reminder(contextLength *int) *string {
	if contextLength == nil || *contextLength <= 0 {
		return nil
	}
	if t.lastPromptTokens == nil {
		return nil
	}
	remaining := *contextLength - *t.lastPromptTokens
	threshold := int(math.Floor(float64(*contextLength) * ContextBudgetFraction))
	if remaining > threshold {
		t.warned = false
		return nil
	}
	if t.warned {
		return nil
	}
	t.warned = true
	coreutil.SessionLog.Debug("Context budget notice raised", map[string]any{
		"remaining":     remaining,
		"contextLength": *contextLength,
	})
	message := fmt.Sprintf(
		"About %s tokens of this model's %s window are left, measured from the last request. Finish the step you are in cleanly, and say what is unfinished if the turn has to end. The todo list and your notes carry over into the next window, so an early stop does not lose them.",
		formatIntThousands(remaining),
		formatIntThousands(*contextLength),
	)
	return &message
}

// formatIntThousands 复刻 JS toLocaleString("en-US") 的千分位逗号。
func formatIntThousands(n int) string {
	negative := n < 0
	if negative {
		n = -n
	}
	s := strconv.Itoa(n)
	out := make([]byte, 0, len(s)+len(s)/3)
	for i, c := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, c)
	}
	if negative {
		return "-" + string(out)
	}
	return string(out)
}
