// 会话目标指示：输入框上方一行显示 GOAL 徽标与截断后的目标文本。
//
// 来源：extensions/cli/src/ui/components/GoalIndicator.tsx
package components

import (
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

const (
	goalMaxVisibleChars = 80
	goalEllipsis        = "..."
)

var goalWhitespacePattern = regexp.MustCompile(`\s+`)

// TruncateGoal 折叠空白并在超长时保留首尾，让窄终端也能读到开头意图。
func TruncateGoal(goal string, maxChars ...int) string {
	limit := goalMaxVisibleChars
	if len(maxChars) > 0 && maxChars[0] > 0 {
		limit = maxChars[0]
	}
	collapsed := strings.TrimSpace(goalWhitespacePattern.ReplaceAllString(goal, " "))
	runes := []rune(collapsed)
	if len(runes) <= limit {
		return collapsed
	}
	budget := limit - len(goalEllipsis)
	if budget < 1 {
		budget = 1
	}
	head := (budget + 1) / 2
	tail := budget / 2
	if tail > len(runes) {
		tail = len(runes)
	}
	tailText := string(runes[len(runes)-tail:])
	if tail == 0 {
		tailText = ""
	}
	return string(runes[:head]) + goalEllipsis + tailText
}

// RenderGoalIndicator 渲染目标行；未设置目标时返回空串。
func RenderGoalIndicator(goal string) string {
	if goal == "" {
		return ""
	}
	theme := compDefaultTheme
	return compStyle(i18n.T("goals.badge", nil)+" ", theme.Accent, "", true, false, false, false, false) +
		compStyle(compSanitizeTerminalText(TruncateGoal(goal)), theme.Text.Primary, "", false, false, false, false, false)
}

// CurrentGoalIndicator 读取当前会话目标并渲染（对应 TS 组件内 getSessionGoal()）。
func CurrentGoalIndicator() string {
	return RenderGoalIndicator(session.GetSessionGoal())
}
