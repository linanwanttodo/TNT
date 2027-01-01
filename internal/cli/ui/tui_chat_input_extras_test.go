// 输入框软换行/@补全/历史搜索提示与图片粘贴的存活链路测试。
package ui

import (
	"strings"
	"testing"

	cliutils "github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatSoftWrap(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.Props.Columns = 40
	long := strings.Repeat("a", 70)
	t18Send(chat, long)
	frame := chat.View()
	lines := strings.Split(frame, "\n")
	rule := strings.Repeat("─", 40)
	start := -1
	for i, line := range lines {
		if line == rule && start == -1 {
			start = i
		} else if line == rule && start != -1 {
			composer := lines[start+1 : i]
			if len(composer) < 2 {
				t.Fatalf("expected wrapped input lines, got %v", composer)
			}
			for _, inputLine := range composer {
				if compRunewidth(inputLine) > 40 {
					t.Fatalf("input line overflows columns: %q (%d)", inputLine, compRunewidth(inputLine))
				}
			}
			return
		}
	}
	t.Fatalf("composer rules not found:\n%s", frame)
}

func TestTUIChatHistorySearchHint(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.ShowIntroMessage = false
	chat.historySearchStart()
	frame := chat.View()
	if !strings.Contains(frame, "history search") {
		t.Fatalf("frame missing history search hint:\n%s", frame)
	}
}

func TestTUIChatImagePaste(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	previous := tuiReadClipboardImage
	tuiReadClipboardImage = func(cliutils.ClipboardReadOptions) *cliutils.ClipboardImage {
		return &cliutils.ClipboardImage{Bytes: []byte("fake-png"), MimeType: "image/png"}
	}
	t.Cleanup(func() { tuiReadClipboardImage = previous })

	chat := t18Chat("")
	chat.ShowIntroMessage = false
	var gotImages map[string][]byte
	chat.OnSubmitImages = func(text string, images map[string][]byte) {
		gotImages = images
	}
	t18Send(chat, "\x16")
	if !strings.Contains(chat.InputBuffer, "[Image #1]") {
		t.Fatalf("input = %q, want image placeholder", chat.InputBuffer)
	}
	t18Send(chat, "\r")
	if len(gotImages) != 1 {
		t.Fatalf("images = %d, want 1", len(gotImages))
	}
}
