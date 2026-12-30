// TUIChat 输入区按键测试：输入 "/he" 后 Tab 补全为 "/help"。
//
// 来源：extensions/cli/src/ui/TUIChat.composerKeys.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatCompletesSlashWithTab(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.SlashCommands = []SlashCommandUIItem{
		{Name: "clear", Description: "d1", Category: "system"},
		{Name: "help", Description: "d5", Category: "system"},
		{Name: "model", Description: "d6", Category: "system"},
	}
	t18Send(chat, "/")
	t18Send(chat, "he")
	if !strings.Contains(chat.View(), "/help") {
		t.Fatalf("palette missing /help: %s", chat.View())
	}
	t18Send(chat, "\t")
	if !strings.Contains(chat.View(), "/help") {
		t.Fatalf("tab completion did not keep /help: %s", chat.View())
	}
	if chat.InputBuffer != "/help " {
		t.Fatalf("InputBuffer = %q, want /help ", chat.InputBuffer)
	}
}
