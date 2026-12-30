// Ctrl+F 历史搜索测试：打开提示、实时过滤与 ctrl+f 走旧匹配、
// Esc 还原、Enter 选中不提交、退格收窄查询。
// 来源：extensions/cli/src/ui/UserInput.historySearch.test.tsx
package ui

import (
	"strings"
	"testing"
	"time"
)

func newHistorySearchComposer(t *testing.T) (*ui183Composer, string) {
	dir := t.TempDir()
	t.Setenv("TNT_INPUT_HISTORY_DIR", dir)
	return newUI183Composer(t, nil), dir
}

func ui183Seed(t *testing.T, h *ui183Composer, lines ...string) {
	t.Helper()
	for _, line := range lines {
		h.feed(line)
		h.waitFrame(func(f string) bool { return strings.Contains(f, line) })
		h.pressEnter()
		h.waitFrame(func(f string) bool { return !strings.Contains(f, line) })
	}
}

func TestComposerHistorySearch(t *testing.T) {
	t.Run("opens the search on an empty history when nothing was submitted yet", func(t *testing.T) {
		h, _ := newHistorySearchComposer(t)
		h.feed("\x06")
		h.waitFrame(func(f string) bool { return strings.Contains(f, "history search") })
		frame := h.frame()
		if !strings.Contains(frame, `history search ""`) || !strings.Contains(frame, "0/0") {
			t.Fatalf("frame:\n%s", frame)
		}
	})

	t.Run("filters the history live and walks older matches with ctrl+f", func(t *testing.T) {
		h, _ := newHistorySearchComposer(t)
		ui183Seed(t, h, "hs-alpha zebra one", "hs-alpha yak two", "hs-beta three")

		h.feed("\x06")
		hint := h.waitFrame(func(f string) bool { return strings.Contains(f, "history search") })
		if !strings.Contains(hint, "0/0") {
			t.Fatalf("hint:\n%s", hint)
		}

		h.feed("hs-alpha")
		frame := h.waitFrame(func(f string) bool { return strings.Contains(f, "1/2") })
		if !strings.Contains(frame, "hs-alpha yak two") {
			t.Fatalf("frame:\n%s", frame)
		}

		h.feed("\x06")
		frame = h.waitFrame(func(f string) bool { return strings.Contains(f, "2/2") })
		if !strings.Contains(frame, "hs-alpha zebra one") {
			t.Fatalf("frame:\n%s", frame)
		}

		h.feed("\x06")
		time.Sleep(100 * time.Millisecond)
		frame = h.frame()
		if !strings.Contains(frame, "2/2") || !strings.Contains(frame, "hs-alpha zebra one") {
			t.Fatalf("frame:\n%s", frame)
		}
	})

	t.Run("esc restores the text the box held before the search", func(t *testing.T) {
		h, _ := newHistorySearchComposer(t)
		ui183Seed(t, h, "hs-keep-me")
		h.feed("hs-keep")
		h.waitFrame(func(f string) bool { return strings.Contains(f, "hs-keep") })

		h.feed("\x06")
		h.waitFrame(func(f string) bool { return strings.Contains(f, "history search") })
		h.feed("\x06")
		h.waitFrame(func(f string) bool { return strings.Contains(f, "hs-keep-me") })

		h.pressEscape()
		frame := h.waitFrame(func(f string) bool {
			return !strings.Contains(f, "history search") && strings.Contains(f, "hs-keep")
		})
		if strings.Contains(frame, "history search") {
			t.Fatalf("frame:\n%s", frame)
		}
	})

	t.Run("enter selects the match without submitting it", func(t *testing.T) {
		h, _ := newHistorySearchComposer(t)
		ui183Seed(t, h, "hs-pick-me")
		submitsBefore := len(h.submits)

		h.feed("\x06")
		h.waitFrame(func(f string) bool { return strings.Contains(f, "history search") })
		h.feed("pick")
		frame := h.waitFrame(func(f string) bool { return strings.Contains(f, "hs-pick-me") })
		if !strings.Contains(frame, "hs-pick-me") {
			t.Fatalf("frame:\n%s", frame)
		}

		h.pressEnter()
		frame = h.waitFrame(func(f string) bool {
			return !strings.Contains(f, "history search") && strings.Contains(f, "hs-pick-me")
		})
		if len(h.submits) != submitsBefore {
			t.Fatalf("submits = %v", h.submits)
		}

		h.pressEnter()
		h.waitFrame(func(string) bool { return len(h.submits) == submitsBefore+1 })
		if h.submits[len(h.submits)-1] != "hs-pick-me" {
			t.Fatalf("submits = %v", h.submits)
		}
	})

	t.Run("backspace narrows the query back out", func(t *testing.T) {
		h, _ := newHistorySearchComposer(t)
		ui183Seed(t, h, "hs-narrow-yes", "hs-narrow-no")

		h.feed("\x06")
		h.waitFrame(func(f string) bool { return strings.Contains(f, "history search") })
		h.feed("hs-narrow-y")
		frame := h.waitFrame(func(f string) bool { return strings.Contains(f, "1/1") })
		if !strings.Contains(frame, "1/1") {
			t.Fatalf("frame:\n%s", frame)
		}

		h.feed("\x7f")
		frame = h.waitFrame(func(f string) bool { return strings.Contains(f, "1/2") })
		if !strings.Contains(frame, "hs-narrow-no") {
			t.Fatalf("frame:\n%s", frame)
		}
	})
}
