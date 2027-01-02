package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/ui/theme"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

func TestTUIChatFooterMarksFullMode(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.Mode = "default"
	if footer := stripANSIForWidth(chat.footerLine(theme.DarkTheme)); strings.Contains(footer, "Full-") {
		t.Fatalf("full mode off should not prefix mode: %q", footer)
	}
	session.SetSessionFullMode(true)
	defer session.SetSessionFullMode(false)
	footer := stripANSIForWidth(chat.footerLine(theme.DarkTheme))
	if !strings.Contains(footer, "Full-Ask") {
		t.Fatalf("full mode on should prefix mode label: %q", footer)
	}
}
