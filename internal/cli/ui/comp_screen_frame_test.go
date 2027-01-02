// ScreenFrame 测试：圆角边框内含正文与底部提示。
// 来源：extensions/cli/src/ui/components/ScreenFrame.test.tsx
package ui

import (
	"strings"
	"testing"
)

func TestScreenFrameRendersBodyAndFooter(t *testing.T) {
	t.Setenv("COLUMNS", "80")
	t.Setenv("LINES", "24")
	frame := RenderScreenFrame([]string{"80x24"}, []string{"footer"}, 80)
	joined := strings.Join(frame, "\n")
	for _, want := range []string{"x", "footer", "╭", "╰"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("frame missing %q:\n%s", want, joined)
		}
	}
	if len(frame) != 24 {
		t.Fatalf("frame lines = %d, want 24", len(frame))
	}
	if !strings.HasPrefix(strings.TrimSpace(frame[len(frame)-1]), "╰") {
		t.Fatalf("frame bottom not on last row:\n%s", joined)
	}
}
