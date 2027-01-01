// TUIChat vim 输入模式测试：插入/普通模式切换、dd、i 回插入、普通模式不触发斜杠面板，
// 以及 Esc 在打断/面板场景仍保持原语义。
//
// 来源：extensions/cli/src/ui/TUIChat.vimMode.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/session"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatVimMode(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	enableVim := func(t *testing.T) {
		t.Helper()
		session.SetEditorMode(session.EditorModeVim)
		t.Cleanup(func() {
			session.SetEditorMode(session.EditorModeDefault)
		})
	}

	t.Run("starts in insert mode and types as before", func(t *testing.T) {
		enableVim(t)
		chat := t18Chat("")
		t18Send(chat, "hello")
		frame := chat.View()
		if !strings.Contains(frame, "hello") || !strings.Contains(frame, "-- INSERT --") {
			t.Fatalf("frame:\n%s", frame)
		}
	})

	t.Run("escape enters normal mode and dd clears the line", func(t *testing.T) {
		enableVim(t)
		chat := t18Chat("")
		t18Send(chat, "hello")
		t18Send(chat, "\x1b")
		if !strings.Contains(chat.View(), "-- NORMAL --") {
			t.Fatalf("frame:\n%s", chat.View())
		}
		t18Send(chat, "dd")
		if strings.Contains(chat.InputBuffer, "hello") {
			t.Fatalf("input = %q, want cleared", chat.InputBuffer)
		}
		if !strings.Contains(chat.View(), "-- NORMAL --") {
			t.Fatalf("frame:\n%s", chat.View())
		}
	})

	t.Run("i returns to insert mode keeping the text", func(t *testing.T) {
		enableVim(t)
		chat := t18Chat("")
		t18Send(chat, "one")
		t18Send(chat, "\x1b")
		t18Send(chat, "0i")
		if !strings.Contains(chat.View(), "-- INSERT --") {
			t.Fatalf("frame:\n%s", chat.View())
		}
		t18Send(chat, "two")
		if !strings.Contains(chat.InputBuffer, "twoone") {
			t.Fatalf("input = %q, want twoone", chat.InputBuffer)
		}
	})

	t.Run("normal mode does not write slash or open the palette", func(t *testing.T) {
		enableVim(t)
		chat := t18Chat("")
		t18Send(chat, "\x1b")
		t18Send(chat, "/help")
		if strings.Contains(chat.InputBuffer, "/help") {
			t.Fatalf("input = %q", chat.InputBuffer)
		}
		if !strings.Contains(chat.View(), "-- NORMAL --") {
			t.Fatalf("frame:\n%s", chat.View())
		}
	})

	t.Run("escape still interrupts a running turn", func(t *testing.T) {
		enableVim(t)
		chat := t18Chat("")
		interrupted := 0
		chat.OnInterrupt = func() { interrupted++ }
		chat.IsWaitingForResponse = true
		t18Send(chat, "\x1b")
		if interrupted != 1 {
			t.Fatalf("interrupted = %d, want 1", interrupted)
		}
		if strings.Contains(chat.View(), "-- NORMAL --") {
			t.Fatalf("frame:\n%s", chat.View())
		}
	})

	t.Run("escape closes the palette instead of switching modes", func(t *testing.T) {
		enableVim(t)
		chat := t18Chat("")
		t18Send(chat, "/")
		t18Send(chat, "\x1b")
		if !strings.Contains(chat.View(), "-- INSERT --") {
			t.Fatalf("frame:\n%s", chat.View())
		}
	})
}
