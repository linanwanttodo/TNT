// 逐工具的连续失败计数：全局"连续失败次数"无法区分构建坏了和搜索词写错，
// 因为任何失败都会把它清零。按工具名分别计数，成功只清该工具自己的计数。
//
// 来源：core/loop/toolFailureTracker.ts
package loop

import (
	"strings"

	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// ToolFailureOptions 是失败追踪的配置。
type ToolFailureOptions struct {
	// Threshold 同一工具连续失败到这个次数时警告，默认 3。
	Threshold int
}

// ToolFailureNotice 是达到阈值时产出的提示。
type ToolFailureNotice struct {
	ToolName            string
	ConsecutiveFailures int
	// LastError 是该工具最近一次错误文本（已截断）。
	LastError string
}

const (
	defaultFailureThreshold = 3
	failureErrorLimit       = 400
)

func summarizeFailure(errorText string) string {
	redacted := coreutil.RedactSecretsForModel(errorText, nil).Text
	collapsed := strings.Join(strings.Fields(redacted), " ")
	r := []rune(collapsed)
	if len(r) > failureErrorLimit {
		return string(r[:failureErrorLimit]) + "..."
	}
	return collapsed
}

// ToolFailureTracker 按工具名记录连续失败。
type ToolFailureTracker struct {
	threshold  int
	failures   map[string]int
	lastErrors map[string]string
	reported   map[string]bool
	order      []string
}

// NewToolFailureTracker 创建追踪器。
func NewToolFailureTracker(options *ToolFailureOptions) *ToolFailureTracker {
	threshold := defaultFailureThreshold
	if options != nil && options.Threshold > 0 {
		threshold = options.Threshold
	}
	return &ToolFailureTracker{
		threshold:  threshold,
		failures:   map[string]int{},
		lastErrors: map[string]string{},
		reported:   map[string]bool{},
	}
}

// Record 记录一次工具调用结果：同一工具第一次达到阈值时返回提示；
// 后续成功清除计数，恢复后还能再次提醒。
func (t *ToolFailureTracker) Record(toolName string, succeeded bool, errorText string) *ToolFailureNotice {
	if succeeded {
		delete(t.failures, toolName)
		delete(t.lastErrors, toolName)
		delete(t.reported, toolName)
		t.removeOrder(toolName)
		return nil
	}
	t.lastErrors[toolName] = summarizeFailure(errorText)
	if _, ok := t.failures[toolName]; !ok {
		t.order = append(t.order, toolName)
	}
	count := t.failures[toolName] + 1
	t.failures[toolName] = count
	if count < t.threshold || t.reported[toolName] {
		return nil
	}
	t.reported[toolName] = true
	return &ToolFailureNotice{
		ToolName:            toolName,
		ConsecutiveFailures: count,
		LastError:           t.lastErrors[toolName],
	}
}

func (t *ToolFailureTracker) removeOrder(toolName string) {
	for i, name := range t.order {
		if name == toolName {
			t.order = append(t.order[:i], t.order[i+1:]...)
			return
		}
	}
}

// ConsecutiveFailures 返回工具当前的连续失败次数。
func (t *ToolFailureTracker) ConsecutiveFailures(toolName string) int {
	return t.failures[toolName]
}

// FailingTools 返回本轮至少失败过一次的工具。
func (t *ToolFailureTracker) FailingTools() []string {
	return append([]string(nil), t.order...)
}

// ResetForNewTurn 清空统计。
func (t *ToolFailureTracker) ResetForNewTurn() {
	t.failures = map[string]int{}
	t.lastErrors = map[string]string{}
	t.reported = map[string]bool{}
	t.order = nil
}
