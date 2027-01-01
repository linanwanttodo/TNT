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

	t.Run("keeps non-ASCII input intact, the way an IME commit arrives", func(t *testing.T) {
		enableVim(t)
		chat := t18Chat("")
		t18Send(chat, "中文输入")
		frame := chat.View()
		if !strings.Contains(frame, "中文输入") || !strings.Contains(frame, "-- INSERT --") {
			t.Fatalf("frame:\n%s", frame)
		}
	})

	t.Run("keeps j and k off the input history in normal mode", func(t *testing.T) {
		enableVim(t)
		chat := t18Chat("")
		submits := 0
		chat.OnSubmit = func(string) { submits++ }
		t18Send(chat, "first")
		t18Send(chat, "\r")
		t18Send(chat, "\x1b")
		t18Send(chat, "k")
		// 历史回填会把 "first" 放回输入框；转录里的旧消息不受影响。
		if chat.InputBuffer != "" {
			t.Fatalf("history recall leaked into normal mode: input = %q", chat.InputBuffer)
		}
		if submits != 1 {
			t.Fatalf("submits = %d, want 1", submits)
		}
	})

	t.Run("still interrupts compaction", func(t *testing.T) {
		enableVim(t)
		chat := t18Chat("")
		interrupted := 0
		chat.OnInterrupt = func() { interrupted++ }
		chat.IsCompacting = true
		t18Send(chat, "\x1b")
		if interrupted != 1 {
			t.Fatalf("interrupted = %d, want 1", interrupted)
		}
		if strings.Contains(chat.View(), "-- NORMAL --") {
			t.Fatalf("compaction escape switched modes:\n%s", chat.View())
		}
	})

	t.Run("does not take Escape away from shell mode", func(t *testing.T) {
		enableVim(t)
		chat := t18Chat("")
		interrupted := 0
		chat.OnInterrupt = func() { interrupted++ }
		t18Send(chat, "!")
		t18Send(chat, "\x1b")
		if interrupted != 0 {
			t.Fatalf("interrupted = %d, want 0", interrupted)
		}
		if strings.Contains(chat.View(), "-- NORMAL --") {
			t.Fatalf("shell escape switched modes:\n%s", chat.View())
		}
	})

	t.Run("does not open the edit selector on a double Escape", func(t *testing.T) {
		enableVim(t)
		chat := t18Chat("")
		t18Send(chat, "\x1b\x1b")
		if chat.EditSelectorOpen {
			t.Fatalf("vim double escape opened the edit selector")
		}
	})

	t.Run("inserts a pasted block instead of running its characters as commands", func(t *testing.T) {
		enableVim(t)
		chat := t18Chat("")
		t18Send(chat, "\x1b")
		if !strings.Contains(chat.View(), "-- NORMAL --") {
			t.Fatalf("frame:\n%s", chat.View())
		}
		t18Send(chat, "\x1b[200~dd\nx\x1b[201~")
		frame := chat.View()
		if !strings.Contains(frame, "-- INSERT --") || !strings.Contains(frame, "dd") {
			t.Fatalf("pasted block should land in insert mode:\n%s", frame)
		}
	})
}

func TestTUIChatVimDisabled(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	disableVim := func(t *testing.T) {
		t.Helper()
		session.SetEditorMode(session.EditorModeDefault)
		t.Cleanup(func() {
			session.SetEditorMode(session.EditorModeDefault)
		})
	}

	t.Run("answers vim keys as ordinary typing and shows no mode badge", func(t *testing.T) {
		disableVim(t)
		chat := t18Chat("")
		t18Send(chat, "dd")
		frame := chat.View()
		if !strings.Contains(frame, "dd") {
			t.Fatalf("typed vim keys lost:\n%s", frame)
		}
		if strings.Contains(frame, "-- INSERT --") || strings.Contains(frame, "-- NORMAL --") {
			t.Fatalf("mode badge shown with vim off:\n%s", frame)
		}
	})

	t.Run("keeps the double Escape edit shortcut", func(t *testing.T) {
		disableVim(t)
		chat := t18Chat("")
		t18Send(chat, "\x1b\x1b")
		if !chat.EditSelectorOpen {
			t.Fatalf("double Escape did not open the edit selector:\n%s", chat.View())
		}
	})
}
