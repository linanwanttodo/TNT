// 回车语义测试：快速输入突发的回车被折成换行、多行粘贴不提交。
// 来源：extensions/cli/src/ui/UserInput.enterKey.test.tsx
package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/utils"
)

// SplitTrailingEnter 位于 internal/cli/utils（对应 extensions/cli/src/utils/coalescedEnter.ts）。
func TestSplitTrailingEnter(t *testing.T) {
	t.Run("separates typed text from the return that ends it", func(t *testing.T) {
		for input, want := range map[string]string{
			"hello\r":   "hello",
			"hello\n":   "hello",
			"hello\r\n": "hello",
			"你好\r":      "你好",
		} {
			got := utils.SplitTrailingEnter(input)
			if got == nil || got.Body != want {
				t.Fatalf("splitTrailingEnter(%q) = %+v, want %q", input, got, want)
			}
		}
	})

	t.Run("keeps pasted line breaks in the text", func(t *testing.T) {
		for _, input := range []string{"line1\nline2", "line1\nline2\n", "hello"} {
			if got := utils.SplitTrailingEnter(input); got != nil {
				t.Fatalf("splitTrailingEnter(%q) = %+v, want nil", input, got)
			}
		}
	})
}

func TestComposerEnterKey(t *testing.T) {
	t.Run("keeps a burst of text and Enter in the buffer, the fast-return guard", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		h.feed("hello\r")
		time.Sleep(60 * time.Millisecond)
		if len(h.submits) != 0 {
			t.Fatalf("submits = %v", h.submits)
		}
		if !strings.Contains(h.frame(), "hello") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.pressEnter()
		time.Sleep(60 * time.Millisecond)
		if len(h.submits) != 1 || h.submits[0] != "hello" {
			t.Fatalf("submits = %v", h.submits)
		}
	})

	t.Run("inserts a bare newline as a line break", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		h.feed("hello")
		time.Sleep(60 * time.Millisecond)
		h.feed("\n")
		time.Sleep(60 * time.Millisecond)
		if len(h.submits) != 0 {
			t.Fatalf("submits = %v", h.submits)
		}
		if !strings.Contains(h.frame(), "hello") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("keeps a multi-line paste in the buffer instead of sending it", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		h.feed("line1\nline2")
		time.Sleep(300 * time.Millisecond)
		if len(h.submits) != 0 {
			t.Fatalf("submits = %v", h.submits)
		}
		if !strings.Contains(h.frame(), "line2") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})
}
