// TUIChat 中断最小测试：输入文本保留、无中断提示行。
// TS 版本直接渲染 UserInput；Go 侧输入区由 TUIChat 模型承载（UserInput 由并行子批次移植），
// 因此这里断言同一 TUIChat 输入模型的行为。
//
// 来源：extensions/cli/src/ui/TUIChat.interruption.minimal.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatInterruptionMinimal(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)

	t.Run("keeps typed text in composer and shows no notice row", func(t *testing.T) {
		chat := t18Chat("")
		submits := 0
		chat.OnSubmit = func(string) { submits++ }
		interrupts := 0
		chat.OnInterrupt = func() { interrupts++ }
		t18Send(chat, "hello without reply")
		if !strings.Contains(chat.View(), "hello without reply") {
			t.Fatalf("typed text missing: %s", chat.View())
		}
		t18Send(chat, "\x1b")
		frame := chat.View()
		if !strings.Contains(frame, "hello without reply") {
			t.Fatalf("typed text lost after Esc: %s", frame)
		}
		if strings.Contains(frame, "Press enter to continue") || strings.Contains(frame, "已由用户中断") {
			t.Fatalf("unexpected interruption notice: %s", frame)
		}
		if submits != 0 || interrupts != 0 {
			t.Fatalf("unexpected callbacks submits=%d interrupts=%d", submits, interrupts)
		}
	})

	t.Run("keeps composer clean of dedicated interruption row", func(t *testing.T) {
		chat := t18Chat("")
		chat.WasInterrupted = true
		frame := chat.View()
		if strings.Contains(frame, "已由用户中断") || strings.Contains(frame, "Interrupted by user") {
			t.Fatalf("frame showed interruption row: %s", frame)
		}
	})
}
