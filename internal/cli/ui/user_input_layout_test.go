// Composer 布局测试：上下两条横线夹住输入行，页脚行带模式与目录，无侧栏。
// 来源：extensions/cli/src/ui/UserInput.layout.test.tsx
package ui

import (
	"regexp"
	"strings"
	"testing"
)

var ui183RuleRe = regexp.MustCompile(`^─+$`)

func TestComposerLayout(t *testing.T) {
	t.Run("wraps the input in two rules and keeps the footer below", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		lines := strings.Split(h.frame(), "\n")
		if len(lines) != 4 {
			t.Fatalf("lines = %d:\n%s", len(lines), h.frame())
		}
		for _, line := range lines {
			if strings.TrimSpace(line) == "" {
				t.Fatalf("unexpected blank line:\n%s", h.frame())
			}
		}
		if !ui183RuleRe.MatchString(lines[0]) {
			t.Fatalf("line 0 = %q", lines[0])
		}
		if !strings.Contains(lines[1], ">") {
			t.Fatalf("line 1 = %q", lines[1])
		}
		if !ui183RuleRe.MatchString(lines[2]) {
			t.Fatalf("line 2 = %q", lines[2])
		}
		if !strings.Contains(lines[3], "Auto") {
			t.Fatalf("line 3 = %q", lines[3])
		}
	})

	t.Run("draws no side rails and shows the mode once", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		frame := h.frame()
		count := 0
		for _, line := range strings.Split(frame, "\n") {
			if ui183RuleRe.MatchString(line) {
				count++
			}
		}
		if count != 2 {
			t.Fatalf("rules = %d", count)
		}
		if strings.Contains(frame, "│") {
			t.Fatal("unexpected side rail")
		}
		if strings.Contains(frame, "[Auto]") {
			t.Fatal("mode badge should be plain")
		}
		if parts := strings.Split(frame, "Auto"); len(parts) != 2 {
			t.Fatalf("mode label appears %d times:\n%s", len(parts)-1, frame)
		}
	})

	t.Run("shows the working directory on the same footer row as the mode", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		lines := strings.Split(h.frame(), "\n")
		footer := lines[len(lines)-1]
		if !strings.Contains(footer, "Auto") {
			t.Fatalf("footer = %q", footer)
		}
		matched, _ := regexp.MatchString(`~|[\\/]`, footer)
		if !matched {
			t.Fatalf("footer has no directory: %q", footer)
		}
	})

	t.Run("uses the gemini pointer, not the claude pointer", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		frame := h.frame()
		if !strings.Contains(frame, "> ") {
			t.Fatalf("frame:\n%s", frame)
		}
		if strings.Contains(frame, "❯ ") {
			t.Fatalf("frame uses claude pointer:\n%s", frame)
		}
	})
}

func TestPromptMarker(t *testing.T) {
	if got := PromptMarker(false, false, false); got.Glyph != "> " || got.Tone != PromptToneSubtle || got.Dim {
		t.Fatalf("marker = %+v", got)
	}
	if got := PromptMarker(false, false, true); !got.Dim {
		t.Fatal("expected dim while busy")
	}
	if got := PromptMarker(true, false, false); got.Glyph != "$ " {
		t.Fatalf("bash glyph = %q", got.Glyph)
	}
	if got := PromptMarker(false, true, false); got.Glyph != "◉ " {
		t.Fatalf("remote glyph = %q", got.Glyph)
	}
}
