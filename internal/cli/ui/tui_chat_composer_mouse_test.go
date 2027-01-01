package ui

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatComposerMouseClickDragDoubleClick(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	t.Setenv("TNT_COPY_ON_SELECT", "0")
	chat := t18Chat("")
	chat.setInput("hello world")
	chat.View()
	row := chat.composerInputTopRow

	if !chat.HandleComposerMouse(row, 2+5, "press") {
		t.Fatal("click in composer was not handled")
	}
	chat.HandleComposerMouse(row, 2+5, "release")
	if got := chat.inputBuffer().Cursor(); got != 5 {
		t.Fatalf("cursor after click = %d, want 5", got)
	}

	chat.HandleComposerMouse(row, 2, "press")
	chat.HandleComposerMouse(row, 2+5, "drag")
	chat.HandleComposerMouse(row, 2+5, "release")
	if got := chat.selectedComposerText(); got != "hello" {
		t.Fatalf("drag selection = %q, want hello", got)
	}

	chat.HandleComposerMouse(row, 2+6, "press")
	chat.HandleComposerMouse(row, 2+6, "release")
	chat.HandleComposerMouse(row, 2+6, "press")
	if got := chat.selectedComposerText(); got != "world" {
		t.Fatalf("double click selection = %q, want world", got)
	}
}
