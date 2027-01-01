// TUIChat 工具展示测试：远程模式渲染、输入稳定与 / 命令菜单指示。
//
// 来源：extensions/cli/src/ui/TUIChat.toolDisplay.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatToolDisplay(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)

	t.Run("renders with tools available", func(t *testing.T) {
		chat := t18Chat("http://localhost:3000")
		if !strings.Contains(chat.View(), "Ask anything") {
			t.Fatalf("frame missing prompt: %s", chat.View())
		}
	})

	t.Run("handles UI with no tools configured", func(t *testing.T) {
		chat := t18Chat("http://localhost:3000")
		if !strings.Contains(chat.View(), "Remote Mode") {
			t.Fatalf("frame missing Remote Mode: %s", chat.View())
		}
	})

	t.Run("maintains UI stability during tool operations", func(t *testing.T) {
		chat := t18Chat("http://localhost:3000")
		t18Send(chat, "Use a tool to help me")
		frame := chat.View()
		if frame == "" {
			t.Fatalf("frame empty")
		}
	})

	t.Run("shows tool-related slash commands", func(t *testing.T) {
		chat := t18Chat("http://localhost:3000")
		t18Send(chat, "/")
		frame := chat.View()
		if !strings.Contains(frame, "/") {
			t.Fatalf("frame missing slash: %s", frame)
		}
		// 建议面板只列候选与位置计数，键位说明不再画在每一帧上。
		hasIndicator := strings.Contains(frame, "(1/") &&
			(strings.Contains(frame, "/help") || strings.Contains(frame, "/exit") || strings.Contains(frame, "/clear"))
		if !hasIndicator {
			t.Fatalf("no slash command indicator in frame: %s", frame)
		}
	})
}
