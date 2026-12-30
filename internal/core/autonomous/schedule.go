// 心跳调度规则：下一次运行时间、到期判断、预算耗尽原因与剩余预算摘要。
// 失败时指数退避（1x, 2x, 4x…）最多一天；速率限制至少休息一小时；
// 成功运行把间隔重置为配置的基础值。
//
// 来源：core/autonomous/schedule.ts
package autonomous

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	DEFAULT_HEARTBEAT_INTERVAL_MINUTES = 45
	MAX_BACKOFF_MINUTES                = 24 * 60
	RATE_LIMIT_MIN_MINUTES             = 60
	MAX_CONSECUTIVE_FAILURES           = 3
	MAX_CONSECUTIVE_NO_PROGRESS        = 2
)

const minuteMs = 60_000

// NextRunOptions 是计算下一次运行时间的参数。
type NextRunOptions struct {
	// IntervalMinutes 是成功运行之间的基础间隔，默认 45 分钟。
	IntervalMinutes *float64
	// ConsecutiveFailures 是本次调度决策前的连续失败次数。
	ConsecutiveFailures int
	// RateLimited 表示供应商返回了速率限制，至少休息一小时。
	RateLimited bool
	// NowMs 是当前时钟毫秒值。
	NowMs int64
}

// FormatISO 把毫秒时间戳格式化为 JS `Date.toISOString()` 形态（UTC，毫秒三位）。
func FormatISO(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z")
}

// ParseISOMillis 解析 ISO 日期；无法解析时返回 ok=false（对应 Date.parse 的 NaN）。
func ParseISOMillis(value string) (int64, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	// JS Date.parse 也接受毫秒/秒精度不一的 ISO 串；Go 用 RFC3339Nano 覆盖。
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t.UnixMilli(), true
	}
	for _, layout := range []string{
		"2006-01-02T15:04:05Z07:00",
		"2006-01-02T15:04:05.000Z07:00",
		"2006-01-02T15:04Z07:00",
		"2006-01-02",
	} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.UnixMilli(), true
		}
	}
	return 0, false
}

// ComputeNextRunAt 计算下一次心跳时间，返回 ISO 字符串。
func ComputeNextRunAt(options NextRunOptions) string {
	baseMinutes := float64(DEFAULT_HEARTBEAT_INTERVAL_MINUTES)
	if options.IntervalMinutes != nil && !math.IsNaN(*options.IntervalMinutes) && !math.IsInf(*options.IntervalMinutes, 0) && *options.IntervalMinutes > 0 {
		baseMinutes = *options.IntervalMinutes
	}
	failures := options.ConsecutiveFailures
	if failures < 0 {
		failures = 0
	}
	exponent := failures
	if exponent > 8 {
		exponent = 8
	}
	multiplier := math.Pow(2, float64(exponent))
	delayMinutes := math.Min(MAX_BACKOFF_MINUTES, baseMinutes*multiplier)
	if options.RateLimited {
		delayMinutes = math.Max(RATE_LIMIT_MIN_MINUTES, delayMinutes)
	}
	return FormatISO(options.NowMs + int64(delayMinutes*minuteMs))
}

// IsGoalDue 判断目标在 nowMs 是否该被心跳唤醒。
func IsGoalDue(goal *AutonomousGoal, nowMs int64) bool {
	if goal.Status != GoalStatusActive {
		return false
	}
	if (goal.RunningSince != nil && *goal.RunningSince != "") || len(goal.Blockers) > 0 {
		return false
	}
	if goal.NextRunAt == nil || *goal.NextRunAt == "" {
		return true
	}
	next, ok := ParseISOMillis(*goal.NextRunAt)
	return !ok || next <= nowMs
}

// BudgetExhaustionReason 返回目标硬预算耗尽的原因，未耗尽返回空串（对应 null）。
func BudgetExhaustionReason(goal *AutonomousGoal, nowMs int64) string {
	budget := goal.Budget
	if budget.MaxTokens != nil && goal.Spent.Tokens >= *budget.MaxTokens {
		return "token budget exhausted"
	}
	if budget.MaxCostUsd != nil && goal.Spent.CostUsd >= *budget.MaxCostUsd {
		return "cost budget exhausted"
	}
	if budget.MaxRuns != nil && float64(goal.Spent.Runs) >= *budget.MaxRuns {
		return "run budget exhausted"
	}
	if budget.MaxWallMinutes != nil && goal.Spent.StartedAt != nil && *goal.Spent.StartedAt != "" {
		if started, ok := ParseISOMillis(*goal.Spent.StartedAt); ok {
			if float64(nowMs-started) >= *budget.MaxWallMinutes*minuteMs {
				return "wall-clock budget exhausted"
			}
		}
	}
	return ""
}

// formatJSNumber 按 JS Number 的常规输出格式化浮点数（无多余尾零）。
func formatJSNumber(value float64) string {
	if value == math.Trunc(value) && !math.IsInf(value, 0) {
		return strconv.FormatFloat(value, 'f', 0, 64)
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// RemainingBudgetSummary 返回给唤醒上下文和报告用的剩余预算摘要。
func RemainingBudgetSummary(goal *AutonomousGoal, nowMs int64) string {
	budget := goal.Budget
	parts := make([]string, 0, 4)
	if budget.MaxTokens != nil {
		remaining := math.Max(0, *budget.MaxTokens-goal.Spent.Tokens)
		parts = append(parts, fmt.Sprintf("tokens %s/%s", formatJSNumber(remaining), formatJSNumber(*budget.MaxTokens)))
	}
	if budget.MaxCostUsd != nil {
		remaining := math.Max(0, *budget.MaxCostUsd-goal.Spent.CostUsd)
		parts = append(parts, fmt.Sprintf("cost $%.4f/$%.4f", remaining, *budget.MaxCostUsd))
	}
	if budget.MaxRuns != nil {
		remaining := math.Max(0, *budget.MaxRuns-float64(goal.Spent.Runs))
		parts = append(parts, fmt.Sprintf("runs %s/%s", formatJSNumber(remaining), formatJSNumber(*budget.MaxRuns)))
	}
	if budget.MaxWallMinutes != nil && goal.Spent.StartedAt != nil && *goal.Spent.StartedAt != "" {
		if started, ok := ParseISOMillis(*goal.Spent.StartedAt); ok {
			elapsedMinutes := math.Max(0, float64(nowMs-started)/minuteMs)
			remaining := math.Max(0, math.Round(*budget.MaxWallMinutes-elapsedMinutes))
			parts = append(parts, fmt.Sprintf("wall %s/%sm", formatJSNumber(remaining), formatJSNumber(*budget.MaxWallMinutes)))
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, ", ")
	}
	return "unbounded"
}
