// 后台任务指示：输入框下方可点击的按类型折叠计数，以及转录区底部的一行提示。
//
// 来源：extensions/cli/src/ui/components/BackgroundTasksIndicator.tsx
package components

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

// jobsKindOrder 固定类型展示顺序（TS 里 Map 按插入顺序迭代，Go 侧用固定顺序保证稳定）。
var jobsKindOrder = []string{
	coreservices.BackgroundJobShell,
	coreservices.BackgroundJobMonitor,
	coreservices.BackgroundJobPolled,
}

func jobsKindLabel(kind string) string {
	switch kind {
	case coreservices.BackgroundJobShell:
		return i18n.T("jobs.kind.shell", nil)
	case coreservices.BackgroundJobMonitor:
		return i18n.T("jobs.kind.monitor", nil)
	case coreservices.BackgroundJobPolled:
		return i18n.T("jobs.kind.polled", nil)
	default:
		return kind
	}
}

// JobsFooterText 是运行中任务的页脚文本：按类型折叠，单个为 `1 shell`，
// 多个为 `N shells`，不同类型用 ` · ` 连接。
func JobsFooterText(counts map[string]int) string {
	parts := make([]string, 0, len(counts))
	seen := map[string]bool{}
	appendKind := func(kind string) {
		count, ok := counts[kind]
		if !ok {
			return
		}
		seen[kind] = true
		label := jobsKindLabel(kind)
		if count == 1 {
			parts = append(parts, fmt.Sprintf("1 %s", label))
		} else {
			parts = append(parts, fmt.Sprintf("%d %ss", count, label))
		}
	}
	for _, kind := range jobsKindOrder {
		appendKind(kind)
	}
	// 未知类型追加在后面，保证不丢数据。
	unknown := make([]string, 0)
	for kind := range counts {
		if !seen[kind] {
			unknown = append(unknown, kind)
		}
	}
	for i := 0; i < len(unknown); i++ {
		for j := i + 1; j < len(unknown); j++ {
			if unknown[j] < unknown[i] {
				unknown[i], unknown[j] = unknown[j], unknown[i]
			}
		}
	}
	for _, kind := range unknown {
		appendKind(kind)
	}
	return strings.Join(parts, " · ")
}

// RenderBackgroundTasksNotice 是转录区底部的一行提示：`↳ N background tasks · ...`。
func RenderBackgroundTasksNotice(runningCount int) string {
	if runningCount <= 0 {
		return ""
	}
	if runningCount == 1 {
		return "  " + string("\u21B3 ") +
			compStyle(i18n.T("jobs.backgroundTasks", map[string]any{"count": runningCount, "plural": ""}), "cyan", "", false, false, false, false, false) +
			compStyle(" · "+i18n.T("jobs.viewOrStop", nil), "", "", false, false, false, false, true)
	}
	return "  " + string("\u21B3 ") +
		compStyle(i18n.T("jobs.backgroundTasks", map[string]any{"count": runningCount, "plural": "s"}), "cyan", "", false, false, false, false, false) +
		compStyle(" · "+i18n.T("jobs.viewOrStop", nil), "", "", false, false, false, false, true)
}

// RenderJobsFooterSegment 渲染状态行里的 `1 shell` 片段；无任务时返回空串。
func RenderJobsFooterSegment(running []coreservices.BackgroundJob) string {
	if len(running) == 0 {
		return ""
	}
	counts := map[string]int{}
	for _, job := range running {
		counts[job.Kind]++
	}
	return compStyle(JobsFooterText(counts), "cyan", "", false, false, false, false, false)
}
