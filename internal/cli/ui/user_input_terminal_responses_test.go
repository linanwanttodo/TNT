// 终端应答测试：启动干净、普通文本（含 "]")可用，迟到/迟到的 OSC、设备属性、
// 终端名称应答不进入输入框，ESC 剥离的粘贴标记走粘贴模式。
// 来源：extensions/cli/src/ui/UserInput.terminalResponses.test.tsx
package ui

import (
	"strings"
	"testing"
	"time"
)

func TestComposerTerminalResponses(t *testing.T) {
	t.Run("starts clean, types, and submits", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		if strings.Contains(h.frame(), "]11;rgb") {
			t.Fatal("initial frame not clean")
		}
		h.feed("abc")
		if !strings.Contains(h.frame(), "abc") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.pressEnter()
		if len(h.submits) != 1 || h.submits[0] != "abc" {
			t.Fatalf("submits = %v", h.submits)
		}
	})

	t.Run("keeps a literal right bracket the user types", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		h.feed("]")
		h.feed("abc")
		if !strings.Contains(h.frame(), "]abc") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("drops a late OSC 11 reply written to stdin", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		h.feed("\x1b]11;rgb:0000/0000/0000\x1b\\")
		h.waitFrame(func(f string) bool { return !strings.Contains(f, "rgb:") })
		if strings.Contains(h.frame(), "rgb:") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.feed("abc")
		if !strings.Contains(h.frame(), "abc") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("drops a late primary device attributes reply", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		h.feed("\x1b[?61;1;21;22;28c")
		time.Sleep(80 * time.Millisecond)
		if strings.Contains(h.frame(), "61;1;21;22") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.feed("abc")
		if !strings.Contains(h.frame(), "abc") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("drops a late terminal name reply", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		h.feed("\x1bP>|VTE(8400)\x1b\\")
		time.Sleep(80 * time.Millisecond)
		if strings.Contains(h.frame(), "VTE") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.feed("abc")
		if !strings.Contains(h.frame(), "abc") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("keeps text typed right after an ALT-Shift-P chord", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		h.feed("\x1bPhello")
		if !strings.Contains(h.frame(), "hello") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("routes ESC-stripped paste markers into paste mode", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		h.feed("\x1b[200~")
		h.feed("hello")
		if strings.Contains(h.frame(), "hello") {
			t.Fatalf("paste should be buffered:\n%s", h.frame())
		}
		h.feed("\x1b[201~")
		if !strings.Contains(h.frame(), "hello") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})
}
