// TUIChat 计划模式测试：Shift+Tab 循环 default→plan→auto→bypass，发送消息后仍可切换。
//
// 来源：extensions/cli/src/ui/TUIChat.planModeBug.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func t18CycleModes(chat *TUIChat, times int) {
	for i := 0; i < times; i++ {
		t18Send(chat, "\x1b[Z")
	}
}

func TestTUIChatPlanModeCycle(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)

	t.Run("start up, cycle to plan, show label, send message", func(t *testing.T) {
		chat := t18Chat("")
		chat.Mode = "default"
		frame := chat.View()
		if !strings.Contains(frame, "Ask anything") {
			t.Fatalf("initial frame missing prompt: %s", frame)
		}
		t18CycleModes(chat, 1)
		frame = chat.View()
		if !strings.Contains(frame, "Plan") || strings.Contains(frame, "[Plan]") {
			t.Fatalf("plan mode label wrong: %s", frame)
		}
		t18Send(chat, "Can you help me analyze this code?")
		t18Send(chat, "\r")
		frame = chat.View()
		if frame == "" || !strings.Contains(frame, "Plan") || !strings.Contains(frame, "Ask anything") {
			t.Fatalf("frame broken after sending in plan mode: %s", frame)
		}
	})

	t.Run("mode switching back and forth", func(t *testing.T) {
		chat := t18Chat("")
		chat.Mode = "default"
		if strings.Contains(chat.View(), "Plan") {
			t.Fatalf("start frame should not show Plan")
		}
		t18CycleModes(chat, 1)
		if !strings.Contains(chat.View(), "Plan") {
			t.Fatalf("expected Plan after one cycle")
		}
		t18CycleModes(chat, 1)
		frame := chat.View()
		if !strings.Contains(frame, "Auto") || strings.Contains(frame, "Plan") {
			t.Fatalf("expected Auto: %s", frame)
		}
		t18CycleModes(chat, 2)
		frame = chat.View()
		if strings.Contains(frame, "Plan") || strings.Contains(frame, "Auto") {
			t.Fatalf("expected default mode: %s", frame)
		}
	})

	t.Run("can switch modes after being in plan mode", func(t *testing.T) {
		chat := t18Chat("")
		chat.Mode = "default"
		t18CycleModes(chat, 1)
		if !strings.Contains(chat.View(), "Plan") {
			t.Fatalf("expected Plan")
		}
		t18Send(chat, "Test message")
		t18Send(chat, "\r")
		t18CycleModes(chat, 2)
		if strings.Contains(chat.View(), "Plan") {
			t.Fatalf("mode stuck in Plan after message: %s", chat.View())
		}
	})
}
