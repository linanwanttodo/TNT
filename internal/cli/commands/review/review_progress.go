// 评审进度表：TS 是 Ink/React 组件（ReviewProgress.tsx），Go 侧把同样的
// 状态与列宽渲染成等宽纯文本行，交互式 TUI 由 batch 18 接管。
//
// 来源：extensions/cli/src/commands/review/ReviewProgress.tsx
package review

import (
	"fmt"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"strings"
	"time"
)

// ReviewState 是单个评审在进度表里的状态。
type ReviewState struct {
	Name      string   `json:"name"`
	Status    string   `json:"status"` // pending | running | pass | fail | error
	StartTime *int64   `json:"startTime,omitempty"`
	Duration  *float64 `json:"duration,omitempty"`
}

// ReviewProgressProps 是进度表的渲染属性。
type ReviewProgressProps struct {
	Checks           []ReviewState
	BaseBranch       string
	ChangedFileCount int
	Loading          bool
}

// StatusIndicator 返回状态文案（TS 里是带颜色/动画的 Ink 元素）。
func StatusIndicator(status string) string {
	switch status {
	case "pending":
		return "◌ Pending"
	case "running":
		return "⟳ Running"
	case "pass":
		return "✓ Pass"
	case "fail":
		return "✗ Fail"
	case "error":
		return "✗ Error"
	}
	return ""
}

// ElapsedTime 返回已用时间文案：pending 显示 "–"，其余按秒四舍五入。
func ElapsedTime(check ReviewState) string {
	if check.Status == "pending" {
		return "–"
	}
	var seconds int64
	if check.Duration != nil {
		seconds = int64(roundFloat(*check.Duration))
	} else if check.StartTime != nil {
		seconds = int64(roundFloat(float64(time.Now().UnixMilli()-*check.StartTime) / 1000))
	}
	return fmt.Sprintf("%ds", seconds)
}

func roundFloat(value float64) float64 {
	if value < 0 {
		return -roundFloat(-value)
	}
	return float64(int64(value + 0.5))
}

const (
	colName   = 22
	colStatus = 16
)

func padRight(text string, width int) string {
	length := jsLength(text)
	if length >= width {
		return text
	}
	return text + strings.Repeat(" ", width-length)
}

// RenderReviewProgress 把进度表渲染成多行文本。
func RenderReviewProgress(props ReviewProgressProps) string {
	lines := make([]string, 0)
	header := "tnt review"
	if props.BaseBranch != "" {
		header += fmt.Sprintf(" ─ %d %s against %s ─ %d changed %s",
			len(props.Checks), plural(len(props.Checks), "review", "reviews"),
			props.BaseBranch, props.ChangedFileCount,
			plural(props.ChangedFileCount, "file", "files"))
	}
	lines = append(lines, header, "")
	lines = append(lines,
		padRight(i18n.T("reviewProgress.colReview", nil), colName)+padRight(i18n.T("reviewProgress.colStatus", nil), colStatus)+i18n.T("reviewProgress.colTime", nil),
		strings.Repeat("─", colName+colStatus+6),
	)
	if props.Loading && len(props.Checks) == 0 {
		lines = append(lines, i18n.T("reviewProgress.loading", nil))
	} else {
		for _, check := range props.Checks {
			lines = append(lines, padRight(check.Name, colName)+padRight(StatusIndicator(check.Status), colStatus)+ElapsedTime(check))
		}
	}
	return strings.Join(lines, "\n")
}
