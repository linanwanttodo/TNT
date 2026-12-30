// ScreenFrame 测试：圆角边框内含正文与底部提示。
// 来源：extensions/cli/src/ui/components/ScreenFrame.test.tsx
package components

import (
	"strings"
	"testing"
)

func TestScreenFrameRendersBodyAndFooter(t *testing.T) {
	size := TerminalSizeOrDefault(80, 24)
	frame := strings.Join(RenderScreenFrame([]string{"80x24"}, []string{"footer"}, size.Columns), "\n")
	for _, want := range []string{"x", "footer", "╭", "╰"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame missing %q:\n%s", want, frame)
		}
	}
}
