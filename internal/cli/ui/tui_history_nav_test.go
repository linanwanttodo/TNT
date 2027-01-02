package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

func TestTUIChatHistoryNavigationShowsHeaderAndIgnoresSlashPalette(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	t.Setenv("TNT_INPUT_HISTORY_DIR", t.TempDir())
	chat := t18Chat("")
	chat.inputHistory().AddEntry("/skills")
	chat.inputHistory().AddEntry("second message")

	chat.HandleKey("", lo18Key{UpArrow: true})
	if chat.InputBuffer != "second message" {
		t.Fatalf("first up = %q", chat.InputBuffer)
	}
	frame := chat.View()
	if !strings.Contains(frame, "History 1/2") {
		t.Fatalf("frame missing history header:\n%s", frame)
	}
	// 上一条是斜杠命令：继续按上不应被斜杠面板接管。
	chat.HandleKey("", lo18Key{UpArrow: true})
	if chat.InputBuffer != "/skills" || chat.historyNavActive == false {
		t.Fatalf("second up = %q active=%v", chat.InputBuffer, chat.historyNavActive)
	}
	if frame := chat.View(); !strings.Contains(frame, "History 2/2") {
		t.Fatalf("frame missing history header:\n%s", frame)
	}
	if strings.Contains(strings.Join(chat.slashPaletteLines(), "\n"), "/list") {
		t.Fatalf("slash palette should not open while browsing history")
	}
	chat.HandleKey("", lo18Key{DownArrow: true})
	if chat.InputBuffer != "second message" {
		t.Fatalf("down = %q", chat.InputBuffer)
	}
	chat.HandleKey("", lo18Key{DownArrow: true})
	if chat.InputBuffer != "" || chat.historyNavActive {
		t.Fatalf("down past newest = %q active=%v", chat.InputBuffer, chat.historyNavActive)
	}
}

func TestInputHistoryCapsAt100(t *testing.T) {
	t.Setenv("TNT_INPUT_HISTORY_DIR", t.TempDir())
	history := coreutils.NewInputHistory()
	for i := 0; i < 130; i++ {
		history.AddEntry("entry-" + itoa(i))
	}
	index, total, _ := history.NavigationPosition()
	_ = index
	if total != 100 {
		t.Fatalf("history size = %d, want 100", total)
	}
}
