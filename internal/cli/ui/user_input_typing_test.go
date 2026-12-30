// composer 快速输入测试：一次突发的字符、逐字符写入以及打开面板时的输入都不丢字。
// 本文件同时提供 composer 测试共用的辅助（把原始字节经 KeypressProcessor 送入 UserInput）。
// 来源：extensions/cli/src/ui/UserInput.typing.test.tsx
package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/ui/contexts"
)

type ui183Composer struct {
	t       *testing.T
	input   *UserInput
	proc    *contexts.KeypressProcessor
	submits []string
	images  []map[string][]byte
}

func contextKeyToInputKey(k contexts.Key) InputKey {
	return InputKey{
		Name: k.Name, Shift: k.Shift, Alt: k.Alt, Ctrl: k.Ctrl, Cmd: k.Cmd,
		Insertable: k.Insertable, Sequence: k.Sequence,
	}
}

func newUI183Composer(t *testing.T, configure func(*UserInputOptions)) *ui183Composer {
	t.Helper()
	h := &ui183Composer{t: t}
	opts := UserInputOptions{
		InputMode:       true,
		AssistantLoaded: true,
		Columns:         80,
		TerminalRows:    24,
		OnSubmit: func(message string, images map[string][]byte) {
			h.submits = append(h.submits, message)
			h.images = append(h.images, images)
		},
	}
	if configure != nil {
		configure(&opts)
	}
	h.input = NewUserInput(opts)
	h.proc = contexts.NewKeypressProcessor(func(k contexts.Key) bool {
		return h.input.HandleKey(contextKeyToInputKey(k))
	}, false)
	return h
}

func (h *ui183Composer) feed(data string) {
	h.proc.Feed(data)
}

func (h *ui183Composer) pressEnter() {
	time.Sleep(50 * time.Millisecond)
	h.feed("\r")
}

func (h *ui183Composer) pressEscape() {
	h.feed("\x1b")
	time.Sleep(80 * time.Millisecond)
}

func (h *ui183Composer) frame() string {
	return strings.Join(h.input.Lines(), "\n")
}

func (h *ui183Composer) waitFrame(want func(string) bool) string {
	h.t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		frame := h.frame()
		if want(frame) {
			return frame
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("timed out waiting for frame; last:\n%s", frame)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestComposerTypingAtSpeed(t *testing.T) {
	t.Run("keeps every character of one burst", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		h.feed("abcdefghij")
		if !strings.Contains(h.frame(), "abcdefghij") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("keeps characters written without waiting for a frame", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		for _, char := range "qwertyuiop" {
			h.feed(string(char))
		}
		if !strings.Contains(h.frame(), "qwertyuiop") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("keeps a burst that arrives while a command palette is open", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		h.feed("/")
		h.feed("he")
		if !strings.Contains(h.frame(), "/he") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.feed("lp")
		if !strings.Contains(h.frame(), "/help") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})
}
