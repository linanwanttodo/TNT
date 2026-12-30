// TUIChat 斜杠命令测试：输入 "/"、过滤 "/exi"、Tab、参数与 Enter 执行。
//
// 来源：extensions/cli/src/ui/TUIChat.slashCommands.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatSlashCommands(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)

	for _, mode := range []string{"local", "remote"} {
		t.Run(mode, func(t *testing.T) {
			newChat := func() *TUIChat {
				if mode == "remote" {
					return t18Chat("http://localhost:3000")
				}
				return t18Chat("")
			}
			assertMode := func(t *testing.T, frame string) {
				if mode == "remote" {
					if !strings.Contains(frame, "Remote Mode") {
						t.Fatalf("remote frame missing Remote Mode: %s", frame)
					}
				} else {
					if strings.Contains(frame, "Remote Mode") || !strings.Contains(frame, "TNT") {
						t.Fatalf("local frame wrong: %s", frame)
					}
				}
			}

			t.Run("shows slash when typing /", func(t *testing.T) {
				chat := newChat()
				t18Send(chat, "/")
				frame := chat.View()
				if !strings.Contains(frame, "/") {
					t.Fatalf("frame missing slash: %s", frame)
				}
				assertMode(t, frame)
			})

			t.Run("filters slash commands when typing /exi", func(t *testing.T) {
				chat := newChat()
				t18Send(chat, "/exi")
				frame := chat.View()
				if !strings.Contains(frame, "/exi") {
					t.Fatalf("frame missing /exi: %s", frame)
				}
				assertMode(t, frame)
			})

			t.Run("handles tab after slash command", func(t *testing.T) {
				chat := newChat()
				t18Send(chat, "/exi")
				if !strings.Contains(chat.View(), "/exi") {
					t.Fatalf("frame missing /exi")
				}
				t18Send(chat, "\t")
				frame := chat.View()
				if frame == "" {
					t.Fatalf("frame empty after tab")
				}
				assertMode(t, frame)
			})

			t.Run("shows slash command menu when typing /", func(t *testing.T) {
				chat := newChat()
				t18Send(chat, "/")
				frame := chat.View()
				if !strings.Contains(frame, "/") {
					t.Fatalf("frame missing slash: %s", frame)
				}
				assertMode(t, frame)
			})

			t.Run("hides dropdown with arguments", func(t *testing.T) {
				chat := newChat()
				t18Send(chat, "/title")
				frame := chat.View()
				if mode == "remote" {
					assertMode(t, frame)
				} else if !strings.Contains(frame, "/title") {
					t.Fatalf("local frame missing /title: %s", frame)
				}
				t18Send(chat, " My Session Title")
				frame = chat.View()
				if !strings.Contains(frame, "My Session Title") {
					t.Fatalf("frame missing arguments: %s", frame)
				}
				if mode == "local" && !strings.Contains(frame, "/title") {
					t.Fatalf("local frame missing /title: %s", frame)
				}
				assertMode(t, frame)
			})

			t.Run("allows Enter to execute command", func(t *testing.T) {
				chat := newChat()
				t18Send(chat, "/title Test Session")
				frame := chat.View()
				if !strings.Contains(frame, "/title") || !strings.Contains(frame, "Test Session") {
					t.Fatalf("frame missing command text: %s", frame)
				}
				t18Send(chat, "\r")
				frame = chat.View()
				if frame == "" {
					t.Fatalf("frame empty after Enter")
				}
				assertMode(t, frame)
			})
		})
	}
}
