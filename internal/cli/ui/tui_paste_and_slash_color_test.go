package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatPasteCollapsesToPlaceholder(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	submitted := ""
	chat.OnSubmit = func(text string) { submitted = text }
	lines := make([]string, 1451)
	for i := range lines {
		lines[i] = "pasted line content"
	}
	chat.insertPasteText(strings.Join(lines, "\n"))
	if chat.InputBuffer != "[Pasted text #1 +1451 lines]" {
		t.Fatalf("InputBuffer = %q, want collapsed paste placeholder", chat.InputBuffer)
	}
	chat.submitInput()
	if !strings.Contains(submitted, "pasted line content") {
		t.Fatalf("submitted message did not expand paste content")
	}
}

func TestTUIChatSlashCommandUsesAccentColor(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	previous := uiColorsEnabled
	uiColorsEnabled = true
	t.Cleanup(func() { uiColorsEnabled = previous })

	chat := t18Chat("")
	chat.setInput("/goal")
	rendered := strings.Join(chat.inputLines(), "\n")
	if !strings.Contains(rendered, tuiStyle("/", tuiTheme().Accent, false, false, false)) {
		t.Fatalf("slash command not colored with accent:\n%q", rendered)
	}
	if strings.Contains(rendered, tuiStyle("/", tuiTheme().Text.Primary, false, false, false)) {
		t.Fatalf("slash command still colored as primary text:\n%q", rendered)
	}
}
