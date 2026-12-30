// 斜杠命令面板本地化测试：切换 locale 后命令描述重新翻译，页脚仍为位置计数。
//
// 来源：extensions/cli/src/ui/SlashCommandUI.locale.test.tsx
package ui

import (
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestSlashCommandUILocale(t *testing.T) {
	i18n.SetLocale(i18n.LocaleZhCN)
	t.Cleanup(func() { i18n.SetLocale(i18n.LocaleEn) })

	panel := NewSlashCommandUI(SlashCommandUIProps{
		AssistantConfigured: true,
		Filter:              "lang",
		SelectedIndex:       0,
	})
	frame := panel.View()
	if !strings.Contains(frame, "语言") {
		t.Fatalf("zh frame missing language description: %s", frame)
	}
	if !regexp.MustCompile(`\(\d+/\d+\)`).MatchString(frame) {
		t.Fatalf("footer position counter missing: %s", frame)
	}
	if strings.Contains(frame, "Language") {
		t.Fatalf("zh frame still shows English description: %s", frame)
	}
	i18n.SetLocale(i18n.LocaleEn)
	if !strings.Contains(panel.View(), "Language") {
		t.Fatalf("en frame did not reload description: %s", panel.View())
	}
}
