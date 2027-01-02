// 斜杠面板的键位与模式徽标：Enter 执行选中项，Tab 只补全；模式名走 i18n。
package ui

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatSlashPaletteEnterRunsSelectedCommand(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.SlashCommands = []SlashCommandUIItem{
		{Name: "theme", Description: "Theme", Category: "system"},
		{Name: "help", Description: "Help", Category: "system"},
	}
	var submitted []string
	chat.OnSubmit = func(text string) { submitted = append(submitted, text) }

	chat.InputBuffer = "/"
	chat.SlashSelected = 0
	chat.HandleKey("", lo18Key{Return: true})
	if len(submitted) != 0 {
		t.Fatalf("Enter on bare slash palette should only insert, got %v", submitted)
	}
	if chat.InputBuffer != "/theme " {
		t.Fatalf("Enter completion buffer = %q, want %q", chat.InputBuffer, "/theme ")
	}

	submitted = nil
	chat.InputBuffer = "/th"
	chat.SlashSelected = 0
	chat.HandleKey("", lo18Key{Return: true})
	if len(submitted) != 0 {
		t.Fatalf("Enter on filtered palette should only insert, got %v", submitted)
	}
	if chat.InputBuffer != "/theme " {
		t.Fatalf("Enter completion buffer = %q, want %q", chat.InputBuffer, "/theme ")
	}
	chat.HandleKey("", lo18Key{Return: true})
	if len(submitted) != 1 || submitted[0] != "/theme" {
		t.Fatalf("second Enter = %v, want [/theme]", submitted)
	}

	submitted = nil
	chat.InputBuffer = "/th"
	chat.SlashSelected = 0
	chat.HandleKey("", lo18Key{Tab: true})
	if len(submitted) != 0 {
		t.Fatalf("Tab should complete, not run: %v", submitted)
	}
	if chat.InputBuffer != "/theme " {
		t.Fatalf("Tab completion buffer = %q, want %q", chat.InputBuffer, "/theme ")
	}
}

func TestTUIChatModeLabelUsesYOLO(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.Mode = "bypassPermissions"
	if got := chat.modeLabel(); got != "YOLO" {
		t.Fatalf("modeLabel = %q, want YOLO", got)
	}
	chat.Mode = "default"
	if got := chat.modeLabel(); got != "Ask" {
		t.Fatalf("modeLabel = %q, want Ask", got)
	}
}
