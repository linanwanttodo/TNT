package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatSlashPaletteShowsAtMostFiveCommands(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.SlashCommands = make([]SlashCommandUIItem, 0, 12)
	for _, name := range []string{"alpha", "beta", "gamma", "delta", "epsilon", "zeta", "eta", "theta"} {
		chat.SlashCommands = append(chat.SlashCommands, SlashCommandUIItem{Name: name, Description: "d", Category: "system"})
	}
	chat.InputBuffer = "/"
	chat.SlashSelected = 0
	lines := chat.slashPaletteLines()
	if got, want := len(lines), slashMaxVisibleCommands+1; got != want {
		t.Fatalf("palette lines = %d, want %d: %v", got, want, lines)
	}

	chat.SlashSelected = len(chat.SlashCommands) - 1
	lines = chat.slashPaletteLines()
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "> /theta") || !strings.Contains(joined, "/delta") {
		t.Fatalf("selection not scrolled into view:\n%s", joined)
	}
	if strings.Contains(joined, "/alpha") {
		t.Fatalf("window should hide the start of the list:\n%s", joined)
	}
}

func TestTUIChatBannerShowsFullLogoWhenTallEnough(t *testing.T) {
	chat := t18Chat("")
	chat.Props.Columns = 80
	chat.Props.Rows = 24
	joined := strings.Join(chat.bannerLines(), "\n")
	for _, row := range brandLargeLogoRows {
		if !strings.Contains(brandShadowFree(joined), strings.TrimRight(row, " ")) {
			t.Fatalf("banner missing logo row %q:\n%s", row, joined)
		}
	}

	chat.Props.Rows = 8
	joined = strings.Join(chat.bannerLines(), "\n")
	if strings.Contains(joined, "██") {
		t.Fatalf("short terminal should omit the logo instead of clipping it:\n%s", joined)
	}
}
