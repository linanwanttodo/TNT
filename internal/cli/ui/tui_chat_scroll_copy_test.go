// 启动横幅随内容滚动、滚动往返与对话文本复制测试。
package ui

import (
	"strings"
	"testing"
	"time"

	cliutils "github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func t38ScrollChat(rows int, turns int) *TUIChat {
	chat := NewTUIChat(TUIChatProps{Columns: 80, Rows: rows})
	chat.ShowIntroMessage = false
	chat.Mode = "auto"
	chat.ChatHistory = t18Conversation(turns)
	return chat
}

func TestTUIChatBannerScrollsWithContent(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	t.Setenv("TNT_ALT_SCREEN", "1")
	chat := t38ScrollChat(30, 20)
	if strings.Contains(chat.View(), "TNT CLI v") {
		t.Fatalf("banner should be scrolled away at the tail:\n%s", chat.View())
	}
	for i := 0; i < 200 && !strings.Contains(chat.View(), "TNT CLI v"); i++ {
		chat.HandleKey("", lo18Key{PageUp: true})
	}
	if !strings.Contains(chat.View(), "TNT CLI v") {
		t.Fatalf("banner never appeared at the top:\n%s", chat.View())
	}
	for i := 0; i < 200; i++ {
		chat.HandleKey("", lo18Key{PageDown: true})
	}
	if !chat.following || strings.Contains(chat.View(), "TNT CLI v") {
		t.Fatalf("banner should scroll away after returning to tail:\n%s", chat.View())
	}
}

func TestTUIChatScrollRoundTrip(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	t.Setenv("TNT_ALT_SCREEN", "1")
	chat := t38ScrollChat(12, 30)

	for i := 0; i < 5; i++ {
		chat.HandleKey("", lo18Key{WheelUp: true})
	}
	if chat.following {
		t.Fatalf("wheel up should leave following mode")
	}
	for i := 0; i < 5; i++ {
		chat.HandleKey("", lo18Key{WheelDown: true})
	}
	if !chat.following {
		t.Fatalf("wheel down back to bottom should restore following")
	}
	if !strings.Contains(chat.View(), "answer 30") {
		t.Fatalf("tail answer missing after wheel round trip:\n%s", chat.View())
	}

	for i := 0; i < 50; i++ {
		chat.HandleKey("", lo18Key{PageUp: true})
	}
	top := chat.View()
	if strings.Contains(top, "Jump to latest message") == false {
		t.Fatalf("top frame missing jump hint:\n%s", top)
	}
	for i := 0; i < 50; i++ {
		chat.HandleKey("", lo18Key{PageDown: true})
	}
	if !chat.following || strings.Contains(chat.View(), "Jump to latest message") {
		t.Fatalf("page down back to tail should restore following:\n%s", chat.View())
	}

	chat.HandleKey("", lo18Key{CtrlEnd: true})
	if !chat.following {
		t.Fatalf("Ctrl+End should enable following")
	}
}

func TestTUIChatTranscriptDragCopy(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	t.Setenv("TNT_ALT_SCREEN", "1")
	t.Setenv("TNT_COPY_ON_SELECT", "0")
	var copied string
	original := tuiCopyText
	tuiCopyText = func(text string, options cliutils.CopyOptions) (cliutils.CopyOutcome, error) {
		copied = text
		return cliutils.CopyOutcome{Channels: []cliutils.CopyChannel{cliutils.CopyChannelOSC52}}, nil
	}
	t.Cleanup(func() { tuiCopyText = original })

	chat := NewTUIChat(TUIChatProps{Columns: 80, Rows: 12})
	chat.ShowIntroMessage = false
	chat.ChatHistory = []core.ChatHistoryItem{
		t18HistoryItem("user", "copy question"),
		t18HistoryItem("assistant", "copy answer"),
	}
	lines := strings.Split(chat.View(), "\n")
	row := -1
	for index, line := range lines {
		if strings.Contains(line, "copy answer") {
			row = index
			break
		}
	}
	if row < 0 {
		t.Fatalf("answer row not found:\n%s", chat.View())
	}
	line := stripANSIForWidth(lines[row])
	end := compRunewidth(line)
	if !chat.HandleTranscriptMouse(row, 0, "press") {
		t.Fatalf("transcript press not handled")
	}
	chat.HandleTranscriptMouse(row, end, "drag")
	chat.HandleTranscriptMouse(row, end, "release")
	if !chat.hasTranscriptSelection() {
		t.Fatalf("drag did not create transcript selection")
	}
	chat.HandleKey("c", lo18Key{Input: "c", Ctrl: true, Shift: true})
	if strings.TrimSpace(copied) != "copy answer" {
		t.Fatalf("copied text = %q, want copy answer", copied)
	}
	if chat.hasTranscriptSelection() {
		t.Fatalf("selection should clear after copy")
	}
}

func TestTUIChatMouseCaptureToggle(t *testing.T) {
	t.Setenv("TNT_ENABLE_MOUSE", "0")
	chat := NewTUIChat(TUIChatProps{Columns: 80, Rows: 12})
	if chat.mouseCapture {
		t.Fatalf("TNT_ENABLE_MOUSE=0 should start with mouse capture off")
	}
	chat.HandleKey("t", lo18Key{Input: "t", Ctrl: true})
	if !chat.mouseCapture {
		t.Fatalf("Ctrl+T should re-enable mouse capture")
	}
}

func TestTUIChatTranscriptMultiClickSelection(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	t.Setenv("TNT_ALT_SCREEN", "1")
	t.Setenv("TNT_COPY_ON_SELECT", "0")
	chat := NewTUIChat(TUIChatProps{Columns: 80, Rows: 12})
	chat.ShowIntroMessage = false
	chat.ChatHistory = []core.ChatHistoryItem{t18HistoryItem("assistant", "alpha beta gamma")}
	now := time.Unix(1000, 0)
	chat.now = func() time.Time { return now }
	row, col := -1, -1
	for index, line := range strings.Split(chat.View(), "\n") {
		if at := strings.Index(stripANSIForWidth(line), "beta"); at >= 0 {
			row, col = index, at
			break
		}
	}
	if row < 0 {
		t.Fatalf("word row not found:\n%s", chat.View())
	}
	chat.HandleTranscriptMouse(row, col, "press")
	chat.HandleTranscriptMouse(row, col, "release")
	now = now.Add(100 * time.Millisecond)
	chat.HandleTranscriptMouse(row, col, "press")
	chat.HandleTranscriptMouse(row, col, "release")
	if got := chat.selectedTranscriptText(); got != "beta" {
		t.Fatalf("double click selected %q, want beta", got)
	}
	now = now.Add(100 * time.Millisecond)
	chat.HandleTranscriptMouse(row, col, "press")
	chat.HandleTranscriptMouse(row, col, "release")
	if got := chat.selectedTranscriptText(); !strings.Contains(got, "alpha beta gamma") {
		t.Fatalf("triple click selected %q, want the whole line", got)
	}
}
