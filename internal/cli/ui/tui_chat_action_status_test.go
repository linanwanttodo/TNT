// TUIChat 状态展示测试：等待响应与压缩历史时只显示各自状态，切换正确。
//
// 来源：extensions/cli/src/ui/TUIChat.actionStatus.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatShowsOnlyResponseStatus(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.IsWaitingForResponse = true
	frame := chat.View()
	if !strings.Contains(frame, "esc to interrupt") {
		t.Fatalf("waiting frame missing interrupt hint: %s", frame)
	}
	if strings.Contains(frame, "Compacting history") {
		t.Fatalf("waiting frame showed compaction message: %s", frame)
	}
}

func TestTUIChatShowsOnlyCompactionStatus(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.IsCompacting = true
	frame := chat.View()
	if !strings.Contains(frame, "Compacting history") || !strings.Contains(frame, "esc to interrupt") {
		t.Fatalf("compaction frame wrong: %s", frame)
	}
}

func TestTUIChatShowsNeitherStatus(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	frame := chat.View()
	if strings.Contains(frame, "Compacting history") {
		t.Fatalf("idle frame showed compaction: %s", frame)
	}
	if !strings.Contains(frame, "Ask anything") {
		t.Fatalf("idle frame missing basic UI: %s", frame)
	}
}

func TestTUIChatStatusTransitions(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.IsCompacting = true
	frame := chat.View()
	if !strings.Contains(frame, "Compacting history") {
		t.Fatalf("expected compaction status: %s", frame)
	}
	if strings.Contains(frame, "⠀⠁⠃⠇⠏⠟⠿⣿") {
		t.Fatalf("compaction frame should not show the response spinner: %s", frame)
	}
	chat.IsCompacting = false
	chat.IsWaitingForResponse = true
	frame = chat.View()
	if strings.Contains(frame, "Compacting history") {
		t.Fatalf("waiting frame should not show compaction: %s", frame)
	}
	if !strings.Contains(frame, "esc to interrupt") {
		t.Fatalf("waiting frame missing interrupt hint: %s", frame)
	}
}
