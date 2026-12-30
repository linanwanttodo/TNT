// TUIChat 消息编辑入口测试：双击 Esc 打开/关闭编辑选择器、导航与单 Esc 不触发。
//
// 来源：extensions/cli/src/ui/TUIChat.editMessage.test.tsx
package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func t18RunBothModes(t *testing.T, name string, fn func(t *testing.T, mode string, chat *TUIChat)) {
	t.Run(name, func(t *testing.T) {
		for _, mode := range []string{"local", "remote"} {
			t.Run(mode, func(t *testing.T) {
				chat := t18Chat("")
				if mode == "remote" {
					chat = t18Chat("http://localhost:3000")
					chat.ShowIntroMessage = false
				}
				fn(t, mode, chat)
			})
		}
	})
}

func TestTUIChatEditMessage(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)

	t18RunBothModes(t, "double Esc opens edit selector", func(t *testing.T, _ string, chat *TUIChat) {
		if strings.Contains(chat.View(), "No user messages to edit") {
			t.Fatalf("selector open before double Esc")
		}
		t18Send(chat, "\x1b\x1b")
		if !strings.Contains(chat.View(), "No user messages to edit") {
			t.Fatalf("double Esc did not open selector: %s", chat.View())
		}
	})

	t18RunBothModes(t, "edit selector handles navigation", func(t *testing.T, _ string, chat *TUIChat) {
		t18Send(chat, "\x1b\x1b")
		if !strings.Contains(chat.View(), "No user messages to edit") {
			t.Fatalf("selector not open")
		}
		t18Send(chat, "j")
		t18Send(chat, "k")
		if !strings.Contains(chat.View(), "No user messages to edit") {
			t.Fatalf("selector closed after navigation")
		}
	})

	t18RunBothModes(t, "edit selector exits with Esc", func(t *testing.T, _ string, chat *TUIChat) {
		t18Send(chat, "\x1b\x1b")
		if !strings.Contains(chat.View(), "No user messages to edit") {
			t.Fatalf("selector not open")
		}
		t18Send(chat, "\x1b")
		if strings.Contains(chat.View(), "No user messages to edit") {
			t.Fatalf("selector stayed open after Esc")
		}
	})

	t18RunBothModes(t, "handles edit flow without crashing", func(t *testing.T, _ string, chat *TUIChat) {
		t18Send(chat, "\x1b\x1b")
		t18Send(chat, "\r")
		t18Send(chat, "Test edit")
		t18Send(chat, "\x1b")
		if chat.View() == "" {
			t.Fatalf("frame empty after edit flow")
		}
	})

	t18RunBothModes(t, "maintains UI stability during edit operations", func(t *testing.T, _ string, chat *TUIChat) {
		t18Send(chat, "\x1b\x1b")
		if !strings.Contains(chat.View(), "No user messages to edit") {
			t.Fatalf("selector did not open")
		}
		t18Send(chat, "k")
		t18Send(chat, "\x1b")
		frame := chat.View()
		if frame == "" || strings.Contains(frame, "No user messages to edit") {
			t.Fatalf("selector did not close cleanly: %s", frame)
		}
	})

	t18RunBothModes(t, "handles rapid navigation", func(t *testing.T, _ string, chat *TUIChat) {
		t18Send(chat, "\x1b\x1b")
		t18Send(chat, "jjjjkkk")
		if chat.View() == "" {
			t.Fatalf("frame empty after rapid navigation")
		}
	})

	t18RunBothModes(t, "handles arrow keys in edit selector", func(t *testing.T, _ string, chat *TUIChat) {
		t18Send(chat, "\x1b\x1b")
		t18Send(chat, "\x1b[A")
		t18Send(chat, "\x1b[B")
		if chat.View() == "" {
			t.Fatalf("frame empty after arrow keys")
		}
	})

	t18RunBothModes(t, "opens edit selector with no chat history", func(t *testing.T, _ string, chat *TUIChat) {
		t18Send(chat, "\x1b\x1b")
		frame := chat.View()
		if frame == "" {
			t.Fatalf("frame empty")
		}
	})

	t18RunBothModes(t, "single Esc does not open edit selector", func(t *testing.T, _ string, chat *TUIChat) {
		now := time.Unix(1000, 0)
		chat.now = func() time.Time { return now }
		t18Send(chat, "\x1b")
		now = now.Add(600 * time.Millisecond)
		t18Send(chat, "\x1b")
		if strings.Contains(chat.View(), "No user messages to edit") {
			t.Fatalf("single Esc opened the selector")
		}
	})

	t18RunBothModes(t, "triple escape stays safe", func(t *testing.T, _ string, chat *TUIChat) {
		t18Send(chat, "\x1b\x1b\x1b")
		if chat.View() == "" {
			t.Fatalf("frame empty after triple Esc")
		}
	})

	t18RunBothModes(t, "does not interfere with normal input", func(t *testing.T, _ string, chat *TUIChat) {
		t18Send(chat, "Hello world")
		if !strings.Contains(chat.View(), "Hello world") {
			t.Fatalf("typed text missing: %s", chat.View())
		}
	})

	t18RunBothModes(t, "does not conflict with other Esc features", func(t *testing.T, _ string, chat *TUIChat) {
		t18Send(chat, "test")
		now := time.Unix(1000, 0)
		chat.now = func() time.Time { return now }
		t18Send(chat, "\x1b")
		now = now.Add(600 * time.Millisecond)
		if chat.View() == "" {
			t.Fatalf("frame empty after Esc")
		}
	})
}
