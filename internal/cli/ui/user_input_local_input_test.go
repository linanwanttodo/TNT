// 本机输入测试：斜杠可继续编辑、IME 中文提交与 Enter 分两次到达、中文不被延迟。
// 来源：extensions/cli/src/ui/UserInput.localInput.test.tsx
package ui

import (
	"strings"
	"testing"
	"time"
)

func TestComposerLocalInput(t *testing.T) {
	t.Run("keeps a bare slash editable instead of freezing on the command palette", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		h.feed("/")
		if !strings.Contains(h.frame(), "/") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.feed("help")
		frame := h.frame()
		if !strings.Contains(frame, "/help") {
			t.Fatalf("frame:\n%s", frame)
		}
		if len(h.submits) != 0 {
			t.Fatalf("submits = %v", h.submits)
		}
	})

	t.Run("submits an IME Chinese commit followed by Enter in a separate read", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		h.feed("修复登录")
		if !strings.Contains(h.frame(), "修复登录") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.pressEnter()
		if len(h.submits) != 1 || h.submits[0] != "修复登录" {
			t.Fatalf("submits = %v", h.submits)
		}
	})

	t.Run("does not delay a normal CJK character behind rapid-paste buffering", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		h.feed("你")
		if !strings.Contains(h.frame(), "你") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.feed("好")
		if !strings.Contains(h.frame(), "你好") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.pressEnter()
		if len(h.submits) != 1 || h.submits[0] != "你好" {
			t.Fatalf("submits = %v", h.submits)
		}
	})

	t.Run("submits a plain slash command without Enter selecting an unintended palette row", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		h.feed("/help")
		if !strings.Contains(h.frame(), "/help") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		time.Sleep(50 * time.Millisecond)
		h.pressEnter()
		h.pressEnter()
		if len(h.submits) != 1 || h.submits[0] != "/help" {
			t.Fatalf("submits = %v", h.submits)
		}
	})
}
