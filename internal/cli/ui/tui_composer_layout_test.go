package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func tuiTestPrompt(lines int) string {
	rows := make([]string, lines)
	for i := range rows {
		rows[i] = fmt.Sprintf("line %d", i)
	}
	return strings.Join(rows, "\n")
}

func TestComposerLayoutCachesAndRewrapsChangedLine(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.setInput("first line\nsecond line")
	first := chat.composerLayout()
	if again := chat.composerLayout(); again != first {
		t.Fatal("layout rebuilt while text and width were unchanged")
	}
	chat.setInput("first line changed\nsecond line")
	next := chat.composerLayout()
	if len(next.rows) != 2 || next.rows[0].text != "first line changed" || next.rows[1].text != "second line" {
		t.Fatalf("rows after edit = %+v", next.rows)
	}
	if next.rows[1].logical != 1 || next.rows[1].startCol != 0 {
		t.Fatalf("row mapping after edit = %+v", next.rows[1])
	}
}

func TestComposerInputWindowRendersVisibleRowsOnly(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.setInput(tuiTestPrompt(1000))
	lines := chat.inputLines()
	if len(lines) != 9 {
		t.Fatalf("rendered input rows = %d, want 9 (30%% of 30 rows)", len(lines))
	}
	// 光标在末尾：窗口落在最后 9 行。
	if !strings.Contains(lines[len(lines)-1], "line 999") {
		t.Fatalf("last visible row = %q, want line 999", lines[len(lines)-1])
	}
	frame := chat.View()
	if !strings.Contains(frame, "↑ 991") {
		t.Fatalf("top rule should mark 991 hidden rows:\n%s", frame)
	}
	if strings.Contains(frame, "↓ ") {
		t.Fatalf("bottom rule should not mark hidden rows at the end:\n%s", frame)
	}

	chat.inputBuffer().SetCursor(0)
	chat.InputBuffer = chat.inputBuffer().Text()
	chat.View()
	frame = chat.View()
	if !strings.Contains(frame, "↓ 991") {
		t.Fatalf("bottom rule should mark 991 hidden rows:\n%s", frame)
	}
	if strings.Contains(frame, "↑ ") {
		t.Fatalf("top rule should not mark hidden rows at the start:\n%s", frame)
	}
}

func TestComposerClickMapsScrolledWindowRow(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	t.Setenv("TNT_COPY_ON_SELECT", "0")
	chat := t18Chat("")
	chat.setInput(tuiTestPrompt(1000))
	chat.View()
	chat.HandleComposerMouse(chat.composerInputTopRow, 2, "press")
	chat.HandleComposerMouse(chat.composerInputTopRow, 2, "release")
	want := 0
	for i := 0; i < 991; i++ {
		want += len(fmt.Sprintf("line %d", i)) + 1
	}
	if cursor := chat.inputBuffer().Cursor(); cursor != want {
		t.Fatalf("cursor after click = %d, want start of line 991 (%d)", cursor, want)
	}
	chat.View()
	chat.selectAllComposer()
	if !strings.HasPrefix(chat.selectedComposerText(), "line 0\n") {
		t.Fatalf("select all should reach hidden rows: %q", chat.selectedComposerText()[:20])
	}
}
