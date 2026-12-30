// Markdown 渲染器数学模式测试：$...$ / $$...$$ 转 Unicode，代码区与货币不改写，可关闭。
//
// 来源：extensions/cli/src/ui/MarkdownRenderer.latex.test.tsx
package ui

import (
	"strings"
	"testing"
)

func tnt250LatexFrame(content string) string {
	return tnt250MDPlain(tnt250MDOf(content))
}

func TestTNT250MarkdownLatex(t *testing.T) {
	t.Run("renders a dollar expression as Unicode", func(t *testing.T) {
		frame := tnt250LatexFrame("The energy is $E = mc^2$ exactly.")
		if !strings.Contains(frame, "mc²") || strings.Contains(frame, "$E") {
			t.Fatalf("frame = %q", frame)
		}
	})

	t.Run("keeps a dollar expression inside a code fence literal", func(t *testing.T) {
		frame := tnt250LatexFrame("```ts\nconst a = $x^2$;\n```")
		if !strings.Contains(frame, "$x^2$") || strings.Contains(frame, "x²") {
			t.Fatalf("frame = %q", frame)
		}
	})

	t.Run("keeps a dollar expression inside an inline code span literal", func(t *testing.T) {
		frame := tnt250LatexFrame("Write `$x^2$` to mean a square.")
		if !strings.Contains(frame, "$x^2$") {
			t.Fatalf("frame = %q", frame)
		}
	})

	t.Run("renders a plain inline formula with no LaTeX command", func(t *testing.T) {
		frame := tnt250LatexFrame("So $a + b = c$ holds.")
		if !strings.Contains(frame, "a + b = c") || strings.Contains(frame, "$a") {
			t.Fatalf("frame = %q", frame)
		}
	})

	t.Run("renders a display formula on its own", func(t *testing.T) {
		frame := tnt250LatexFrame("$$a = b$$")
		if !strings.Contains(frame, "a = b") || strings.Contains(frame, "$$") {
			t.Fatalf("frame = %q", frame)
		}
	})

	t.Run("leaves currency alone", func(t *testing.T) {
		frame := tnt250LatexFrame("It costs $5 and $10.")
		if !strings.Contains(frame, "$5 and $10") {
			t.Fatalf("frame = %q", frame)
		}
	})

	t.Run("hands the text through unchanged when rendering is off", func(t *testing.T) {
		mdResetLatexMathForTests()
		t.Cleanup(mdResetLatexMathForTests)
		mdSetLatexMathEnabled(false)
		frame := tnt250LatexFrame("The energy is $E = mc^2$ exactly.")
		if !strings.Contains(frame, "$E = mc^2$") || strings.Contains(frame, "mc²") {
			t.Fatalf("frame = %q", frame)
		}
	})
}
