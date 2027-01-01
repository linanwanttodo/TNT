// 右键菜单、滚动条列、建议面板悬停与滚轮加速的交互测试。
// 来源：extensions/cli/src/ui/TUIChat.tsx（ContextMenu / ScrollBarColumn 接线）与
// extensions/cli/src/ui/components/ContextMenu.test.tsx。
package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/ui/selection"
	cliutils "github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatContextMenu(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	t.Setenv("TNT_RIGHT_CLICK_MENU", "1")

	setup := func() *TUIChat {
		chat := t18Chat("")
		chat.ShowIntroMessage = false
		chat.ChatHistory = []core.ChatHistoryItem{t18HistoryItem("user", "hello world")}
		_ = chat.View()
		return chat
	}

	t.Run("right click opens the menu with entries", func(t *testing.T) {
		chat := setup()
		if !chat.HandleRightClick(0, 0) {
			t.Fatal("right click not handled")
		}
		if chat.contextMenu == nil {
			t.Fatal("context menu did not open")
		}
		frame := chat.View()
		for _, want := range []string{"Copy", "Paste", "Select all", "╭"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
	})

	t.Run("up and down skip disabled entries", func(t *testing.T) {
		chat := setup()
		chat.HandleRightClick(0, 0)
		// 无选区时 Copy 禁用，初始高亮在 Paste。
		if got := chat.contextMenu.SelectedIndex; got != 1 {
			t.Fatalf("initial selection = %d, want 1 (paste)", got)
		}
		chat.HandleKey("", lo18Key{DownArrow: true})
		if got := chat.contextMenu.SelectedIndex; got != 2 {
			t.Fatalf("down selection = %d, want 2 (select all)", got)
		}
		chat.HandleKey("", lo18Key{UpArrow: true})
		if got := chat.contextMenu.SelectedIndex; got != 1 {
			t.Fatalf("up selection = %d, want 1", got)
		}
	})

	t.Run("enter runs the highlighted entry and closes the menu", func(t *testing.T) {
		chat := setup()
		chat.HandleRightClick(0, 0)
		chat.HandleKey("", lo18Key{DownArrow: true})
		chat.HandleKey("", lo18Key{Return: true})
		if chat.contextMenu != nil {
			t.Fatal("menu stayed open after enter")
		}
		if !chat.hasTranscriptSelection() {
			t.Fatalf("select all did not select the transcript")
		}
	})

	t.Run("escape closes the menu without running anything", func(t *testing.T) {
		chat := setup()
		chat.HandleRightClick(0, 0)
		chat.HandleKey("", lo18Key{Escape: true})
		if chat.contextMenu != nil {
			t.Fatal("menu stayed open after escape")
		}
	})

	t.Run("clicking an enabled entry runs its action", func(t *testing.T) {
		chat := setup()
		chat.HandleRightClick(0, 0)
		// 菜单第三项是 Select all。
		top := chat.contextMenu.Menu.MenuTop()
		left := chat.contextMenu.Menu.MenuLeft()
		if !chat.HandleContextMenuMouse(top+3, left+1, "press") {
			t.Fatal("menu click not handled")
		}
		if chat.contextMenu != nil {
			t.Fatal("menu stayed open after click")
		}
		if !chat.hasTranscriptSelection() {
			t.Fatal("select all action did not run")
		}
	})

	t.Run("hover highlights an enabled entry", func(t *testing.T) {
		chat := setup()
		chat.HandleRightClick(0, 0)
		top := chat.contextMenu.Menu.MenuTop()
		left := chat.contextMenu.Menu.MenuLeft()
		chat.HandleContextMenuMouse(top+3, left+1, "move")
		if got := chat.contextMenu.SelectedIndex; got != 2 {
			t.Fatalf("hover selection = %d, want 2", got)
		}
	})

	t.Run("right click with a selection copies instead of opening the menu", func(t *testing.T) {
		chat := setup()
		chat.selectAllTranscript()
		copiedText := ""
		original := tuiCopyText
		t.Cleanup(func() { tuiCopyText = original })
		tuiCopyText = func(text string, opts cliutils.CopyOptions) (cliutils.CopyOutcome, error) {
			copiedText = text
			return cliutils.CopyOutcome{Channels: []cliutils.CopyChannel{cliutils.CopyChannelOSC52}}, nil
		}
		chat.HandleRightClick(0, 0)
		if chat.contextMenu != nil {
			t.Fatal("menu opened although the transcript had a selection")
		}
		if !strings.Contains(copiedText, "hello world") {
			t.Fatalf("copied text = %q, want the transcript selection", copiedText)
		}
		if !chat.hasTranscriptSelection() {
			t.Fatal("right-click copy should keep the highlight")
		}
		if !strings.Contains(chat.View(), "copied") {
			t.Fatalf("frame missing the copy hint:\n%s", chat.View())
		}
	})

	t.Run("right click with a composer selection copies it", func(t *testing.T) {
		chat := setup()
		t18Send(chat, "hello world")
		chat.selectAllComposer()
		copiedText := ""
		original := tuiCopyText
		t.Cleanup(func() { tuiCopyText = original })
		tuiCopyText = func(text string, opts cliutils.CopyOptions) (cliutils.CopyOutcome, error) {
			copiedText = text
			return cliutils.CopyOutcome{Channels: []cliutils.CopyChannel{cliutils.CopyChannelOSC52}}, nil
		}
		chat.HandleRightClick(0, 0)
		if chat.contextMenu != nil {
			t.Fatal("menu opened although the composer had a selection")
		}
		if copiedText != "hello world" {
			t.Fatalf("copied text = %q, want hello world", copiedText)
		}
	})

	t.Run("disabled menu keeps right click as copy", func(t *testing.T) {
		t.Setenv("TNT_RIGHT_CLICK_MENU", "0")
		chat := setup()
		chat.selectAllTranscript()
		copied := false
		original := tuiCopyText
		t.Cleanup(func() { tuiCopyText = original })
		tuiCopyText = func(text string, opts cliutils.CopyOptions) (cliutils.CopyOutcome, error) {
			copied = true
			return cliutils.CopyOutcome{Channels: []cliutils.CopyChannel{cliutils.CopyChannelNative}}, nil
		}
		chat.HandleRightClick(0, 0)
		if chat.contextMenu != nil {
			t.Fatal("menu opened while right-click menu is disabled")
		}
		if !copied {
			t.Fatal("right click with the menu disabled should copy the selection")
		}
	})
}

func TestTUIChatScrollbarColumn(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	t.Setenv("TNT_ALT_SCREEN", "1")

	t.Run("draws a column only when the transcript scrolls", func(t *testing.T) {
		short := t18TranscriptChat()
		short.ChatHistory = t18Conversation(1)
		for _, line := range strings.Split(short.View(), "\n") {
			if strings.HasSuffix(line, "│") || strings.HasSuffix(line, "█") {
				t.Fatalf("short transcript should not draw a scrollbar: %q", line)
			}
		}
		tall := t18TranscriptChat()
		tall.ChatHistory = t18Conversation(20)
		frame := tall.View()
		lines := strings.Split(frame, "\n")
		found := false
		for _, line := range lines {
			if strings.HasSuffix(line, "│") || strings.HasSuffix(line, "█") {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("tall transcript missing scrollbar column:\n%s", frame)
		}
		if strings.Contains(strings.Join(lines[len(lines)-5:], "\n"), "│") {
			t.Fatalf("composer rows should not carry the scrollbar:\n%s", frame)
		}
	})
}

func TestTUIChatSuggestionMouseHover(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.ShowIntroMessage = false
	t18Send(chat, "/")
	frame := chat.View()
	row := -1
	lines := strings.Split(frame, "\n")
	for index, line := range lines {
		if strings.Contains(line, "  /clear") {
			row = index
			break
		}
	}
	if row < 0 {
		t.Fatalf("second command row not found:\n%s", frame)
	}
	if !chat.HandleSuggestionHover(row) {
		t.Fatal("hover over the second row should move the selection")
	}
	if chat.SlashSelected != 1 {
		t.Fatalf("SlashSelected = %d, want 1", chat.SlashSelected)
	}
	if !strings.Contains(chat.View(), "> /clear") {
		t.Fatalf("highlight did not move:\n%s", chat.View())
	}
}

func TestTUIChatWheelAcceleration(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	t.Setenv("TNT_ALT_SCREEN", "1")
	chat := t18TranscriptChat()
	chat.ChatHistory = t18Conversation(20)
	now := time.Unix(1000, 0)
	chat.now = func() time.Time { return now }
	_ = chat.View()
	chat.wheelUp()
	first := chat.scrollTop
	now = now.Add(50 * time.Millisecond)
	chat.wheelUp()
	second := chat.scrollTop
	if got := first - second; got < 2 {
		t.Fatalf("fast wheel spin should move more than one row, moved %d", got)
	}
	// 一次孤立滚动只走一行。
	chat.wheelDown()
	before := chat.scrollTop
	now = now.Add(2 * time.Second)
	chat.wheelUp()
	if got := before - chat.scrollTop; got != 1 {
		t.Fatalf("isolated notch moved %d rows, want 1", got)
	}
}

func TestTUIChatQueuedHintRow(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18TranscriptChat()
	chat.QueuedMessages = []string{"first", "second"}
	frame := chat.View()
	if !strings.Contains(frame, "ctrl+x remove") {
		t.Fatalf("queued shortcut hint missing:\n%s", frame)
	}
}

var _ = selection.ContextMenuTargetTranscript

func TestTUIChatSubmenuMouseOpensChildren(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.ShowIntroMessage = false
	t18Send(chat, "/permissions")
	frame := chat.View()
	row := -1
	for index, line := range strings.Split(frame, "\n") {
		if strings.Contains(line, "/permissions") && !strings.Contains(line, "Ask anything") {
			row = index
			break
		}
	}
	if row < 0 {
		t.Fatalf("permissions row not found:\n%s", frame)
	}
	chat.ClickRow(row + 1)
	frame = chat.View()
	if !strings.Contains(frame, "-- /permissions --") {
		t.Fatalf("clicking the parent did not open its children:\n%s", frame)
	}
	t18Send(chat, "\x1b")
	if strings.Contains(chat.View(), "-- /permissions --") {
		t.Fatalf("escape did not close the second level:\n%s", chat.View())
	}
}
