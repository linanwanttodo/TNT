// GoalIndicator 测试：目标文本空白折叠、首尾截断与空目标不渲染。
//
// 来源：extensions/cli/src/ui/components/GoalIndicator.test.tsx
package components

import (
	"strings"
	"testing"
)

func TestTruncateGoal(t *testing.T) {
	t.Run("collapses whitespace", func(t *testing.T) {
		if got := TruncateGoal("ship  the   cli\nresume"); got != "ship the cli resume" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("keeps the head and tail when longer than the limit", func(t *testing.T) {
		goal := strings.Repeat("a", 60) + strings.Repeat("b", 60)
		truncated := TruncateGoal(goal, 20)
		if len([]rune(truncated)) != 20 {
			t.Fatalf("length = %d, want 20", len([]rune(truncated)))
		}
		if !strings.HasPrefix(truncated, "aaaa") || !strings.HasSuffix(truncated, "bbbb") {
			t.Fatalf("truncated = %q", truncated)
		}
		if !strings.Contains(truncated, "...") {
			t.Fatalf("truncated missing ellipsis: %q", truncated)
		}
	})

	t.Run("returns short goals unchanged", func(t *testing.T) {
		if got := TruncateGoal("one small goal", 80); got != "one small goal" {
			t.Fatalf("got %q", got)
		}
	})
}

func TestGoalIndicator(t *testing.T) {
	t191SetLocaleEn(t)

	t.Run("renders nothing when no goal is set", func(t *testing.T) {
		if strings.Contains(RenderGoalIndicator(""), "GOAL") {
			t.Fatal("empty goal should render nothing")
		}
	})

	t.Run("renders the goal line above the composer", func(t *testing.T) {
		frame := RenderGoalIndicator("Ship the TNT cli resume flow")
		if !strings.Contains(frame, "GOAL") || !strings.Contains(frame, "Ship the TNT cli resume flow") {
			t.Fatalf("frame = %q", frame)
		}
	})
}
