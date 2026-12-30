// TUIChat 消息展示测试：空对话、输入提示与消息顺序（本地/远程两模式）。
//
// 来源：extensions/cli/src/ui/TUIChat.messages.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatMessages(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)

	t.Run("displays empty chat correctly", func(t *testing.T) {
		for _, mode := range []string{"local", "remote"} {
			t.Run(mode, func(t *testing.T) {
				chat := t18Chat("")
				if mode == "remote" {
					chat = t18Chat("http://localhost:3000")
				} else {
					chat.Mode = "default"
				}
				frame := chat.View()
				if !strings.Contains(frame, "Ask anything") || !strings.Contains(frame, "Ask") {
					t.Fatalf("frame missing prompt/mode: %s", frame)
				}
				if mode == "remote" && !strings.Contains(frame, "Remote Mode") {
					t.Fatalf("remote frame missing Remote Mode")
				}
				if mode == "local" && (strings.Contains(frame, "Remote Mode") || !strings.Contains(frame, "TNT")) {
					t.Fatalf("local frame wrong: %s", frame)
				}
			})
		}
	})

	t.Run("shows input prompt hints", func(t *testing.T) {
		chat := t18Chat("")
		frame := chat.View()
		for _, want := range []string{"Ask anything", "/ for slash commands", "@ for context", "TNT"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q: %s", want, frame)
			}
		}
	})

	t.Run("displays messages in order", func(t *testing.T) {
		for _, mode := range []string{"local", "remote"} {
			t.Run(mode, func(t *testing.T) {
				chat := t18Chat("")
				if mode == "remote" {
					chat = t18Chat("http://localhost:3000")
				}
				chat.ChatHistory = []core.ChatHistoryItem{
					t18HistoryItem("user", "First message"),
					t18HistoryItem("assistant", "First response"),
					t18HistoryItem("user", "Second message"),
					t18HistoryItem("assistant", "Second response"),
				}
				frame := chat.View()
				if !strings.Contains(frame, "Ask anything") {
					t.Fatalf("frame missing prompt")
				}
				first := strings.Index(frame, "First message")
				second := strings.Index(frame, "Second message")
				if first < 0 || second < 0 || first > second {
					t.Fatalf("messages out of order: %s", frame)
				}
				if mode == "local" {
					if !strings.Contains(frame, "@ for context") || !strings.Contains(frame, "/ for slash commands") {
						t.Fatalf("local hints missing: %s", frame)
					}
				}
			})
		}
	})
}
