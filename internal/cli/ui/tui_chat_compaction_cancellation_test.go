// TUIChat 压缩取消测试：ESC 能中断压缩与响应，压缩状态带中断提示。
//
// 来源：extensions/cli/src/ui/TUIChat.compactionCancellation.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatCallsInterruptOnEscapeDuringCompaction(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.IsCompacting = true
	calls := 0
	chat.OnInterrupt = func() { calls++ }
	t18Send(chat, "\x1b")
	if calls != 1 {
		t.Fatalf("OnInterrupt called %d times, want 1", calls)
	}
}

func TestTUIChatCompactionStatusWithInterruptHint(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.IsCompacting = true
	frame := chat.View()
	if !strings.Contains(frame, "Compacting history") || !strings.Contains(frame, "esc to interrupt") {
		t.Fatalf("compaction frame wrong: %s", frame)
	}
}

func TestTUIChatPrioritizesCompactionCancellation(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.IsWaitingForResponse = true
	chat.IsCompacting = true
	calls := 0
	chat.OnInterrupt = func() { calls++ }
	t18Send(chat, "\x1b")
	if calls != 1 {
		t.Fatalf("OnInterrupt called %d times, want 1", calls)
	}
}
