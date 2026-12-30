// 斜杠面板 Tab 补全测试：从裸斜杠用 ↓ 选择后 Tab 补全到选中命令。
// 来源：extensions/cli/src/ui/UserInput.tabCompletion.test.tsx
package ui

import (
	"regexp"
	"strings"
	"testing"
)

func TestSlashPaletteTabCompletionFromBareSlash(t *testing.T) {
	h := newUI183Composer(t, func(opts *UserInputOptions) {
		opts.Commands = []SlashCommand{
			{Name: "back", Description: "d1", Category: "system"},
			{Name: "clear", Description: "d2", Category: "system"},
		}
	})
	h.feed("/")
	if !strings.Contains(h.frame(), "/back") {
		t.Fatalf("palette not open:\n%s", h.frame())
	}
	counter := regexp.MustCompile(`\(\d+/\d+\)`)
	frame := h.frame()
	if !counter.MatchString(frame) {
		t.Fatalf("missing position counter:\n%s", frame)
	}
	if strings.Contains(frame, "to navigate") || strings.Contains(frame, "Tab to complete") {
		t.Fatalf("unexpected legend in frame:\n%s", frame)
	}

	h.feed("\x1b[B")
	h.feed("\t")
	if !strings.Contains(h.frame(), "> /clear") {
		t.Fatalf("frame:\n%s", h.frame())
	}
}
