// TUIChat @ 文件搜索输入测试：@ 与多 @ 文本保持可见、不崩溃。
//
// 来源：extensions/cli/src/ui/TUIChat.fileSearch.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatFileSearch(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)

	t.Run("shows @ when typed", func(t *testing.T) {
		chat := t18Chat("")
		t18Send(chat, "@")
		frame := chat.View()
		if !strings.Contains(frame, "@") {
			t.Fatalf("frame missing @: %s", frame)
		}
		if strings.Contains(frame, "Remote Mode") {
			t.Fatalf("local mode frame showed Remote Mode")
		}
		if !strings.Contains(frame, "TNT") {
			t.Fatalf("frame missing TNT: %s", frame)
		}
	})

	t.Run("shows text after @", func(t *testing.T) {
		chat := t18Chat("")
		t18Send(chat, "@READ")
		frame := chat.View()
		if !strings.Contains(frame, "@READ") {
			t.Fatalf("frame missing @READ: %s", frame)
		}
		if strings.Contains(frame, "Remote Mode") {
			t.Fatalf("local mode frame showed Remote Mode")
		}
	})

	t.Run("handles multiple @ characters", func(t *testing.T) {
		chat := t18Chat("")
		t18Send(chat, "@@test")
		frame := chat.View()
		if !strings.Contains(frame, "@@test") || !strings.Contains(frame, "TNT") {
			t.Fatalf("frame wrong: %s", frame)
		}
	})

	t.Run("handles @ without crashing", func(t *testing.T) {
		chat := t18Chat("")
		t18Send(chat, "@")
		frame := chat.View()
		if frame == "" || !strings.Contains(frame, "@") {
			t.Fatalf("frame wrong: %s", frame)
		}
	})
}
