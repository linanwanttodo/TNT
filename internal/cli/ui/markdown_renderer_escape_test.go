// Markdown 渲染器终端安全测试：OSC 标题序列不穿透，SGR 颜色保留。
//
// 来源：extensions/cli/src/ui/MarkdownRenderer.escape.test.tsx
package ui

import (
	"strings"
	"testing"
)

const (
	tnt250ESC = "\x1b"
	tnt250BEL = "\x07"
)

func TestTNT250MarkdownTerminalSafety(t *testing.T) {
	t.Run("does not pass an OSC title change through to the terminal", func(t *testing.T) {
		frame := tnt250MDOf("done " + tnt250ESC + "]0;pwned" + tnt250BEL + " more")
		if strings.Contains(frame, tnt250ESC+"]0;") {
			t.Fatalf("frame leaked OSC sequence: %q", frame)
		}
		if !strings.Contains(frame, "done") || !strings.Contains(frame, "more") {
			t.Fatalf("frame = %q", frame)
		}
	})

	t.Run("keeps SGR colour that a tool printed on purpose", func(t *testing.T) {
		frame := tnt250MDOf("x" + tnt250ESC + "[31mfailed" + tnt250ESC + "[39m")
		if !strings.Contains(frame, tnt250ESC+"[31m") {
			t.Fatalf("frame = %q", frame)
		}
	})
}
