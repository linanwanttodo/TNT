// TUIChat 输入测试：输入回显、Enter 提交与特殊字符（本地/远程两模式）。
//
// 来源：extensions/cli/src/ui/TUIChat.input.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatInput(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)

	t.Run("shows typed text in input field", func(t *testing.T) {
		for _, mode := range []string{"local", "remote"} {
			t.Run(mode, func(t *testing.T) {
				chat := t18Chat("")
				if mode == "remote" {
					chat = t18Chat("http://localhost:3000")
				}
				t18Send(chat, "Testing 123")
				frame := strings.ToLower(chat.View())
				if !strings.Contains(frame, "testing") && !strings.Contains(frame, "123") && !strings.Contains(frame, "ask anything") {
					t.Fatalf("typed text not reflected: %s", frame)
				}
				if mode == "remote" && !strings.Contains(chat.View(), "Remote Mode") {
					t.Fatalf("remote frame missing Remote Mode")
				}
				if mode == "local" && strings.Contains(chat.View(), "Remote Mode") {
					t.Fatalf("local frame showed Remote Mode")
				}
			})
		}
	})

	t.Run("handles Enter key to submit", func(t *testing.T) {
		for _, mode := range []string{"local", "remote"} {
			t.Run(mode, func(t *testing.T) {
				chat := t18Chat("")
				if mode == "remote" {
					chat = t18Chat("http://localhost:3000")
				}
				if !strings.Contains(chat.View(), "Ask anything") {
					t.Fatalf("initial frame missing prompt")
				}
				t18Send(chat, "\r")
				after := chat.View()
				if after == "" || !strings.Contains(after, "Ask anything") {
					t.Fatalf("frame changed unexpectedly after Enter: %s", after)
				}
				if mode == "local" {
					if !strings.Contains(after, "@ for context") || !strings.Contains(after, "/ for slash commands") {
						t.Fatalf("local hints missing: %s", after)
					}
				}
			})
		}
	})

	t.Run("handles special characters", func(t *testing.T) {
		for _, mode := range []string{"local", "remote"} {
			t.Run(mode, func(t *testing.T) {
				chat := t18Chat("")
				if mode == "remote" {
					chat = t18Chat("http://localhost:3000")
				}
				t18Send(chat, "!@#$%^&*()")
				frame := chat.View()
				if frame == "" {
					t.Fatalf("frame empty")
				}
				if mode == "local" {
					if !strings.Contains(frame, "!@#$%^&*()") || !strings.Contains(frame, "TNT") {
						t.Fatalf("local frame wrong: %s", frame)
					}
				}
			})
		}
	})
}
