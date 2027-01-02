// 状态点颜色、复制提示与折叠高度刷新回归测试。
package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestToolDotRendersStatusColor(t *testing.T) {
	previous := uiColorsEnabled
	uiColorsEnabled = true
	t.Cleanup(func() { uiColorsEnabled = previous })

	for _, tc := range []struct {
		status string
		color  string
	}{
		{"done", DarkTheme.Status.Success},
		{"errored", DarkTheme.Status.Error},
	} {
		state := c192MockToolState(func(s *core.ToolCallState) { s.Status = tc.status })
		frame := c192Join(RenderToolItemDisplay(ToolItemDisplayProps{ToolState: state}))
		want := uiStyle(c192ClaudeDot(), tc.color, "", false, false, false, false, false)
		if !strings.Contains(frame, want) {
			t.Fatalf("%s dot not styled with %q: %q", tc.status, tc.color, frame)
		}
	}
}

func TestTUIChatShowsCopiedToastTopRight(t *testing.T) {
	ClearSessionNotices()
	t.Cleanup(ClearSessionNotices)
	t.Setenv("TNT_ALT_SCREEN", "1")
	t18SetLocale(t, i18n.LocaleEn)
	now := time.Unix(1000, 0)
	chat := NewTUIChat(TUIChatProps{Columns: 60, Rows: 12})
	chat.ShowIntroMessage = false
	chat.now = func() time.Time { return now }
	chat.showCopyToast()
	frame := chat.View()
	if !strings.Contains(frame, "Copied!") {
		t.Fatalf("toast missing:\n%s", frame)
	}
	now = now.Add(2 * time.Second)
	if strings.Contains(chat.View(), "Copied!") {
		t.Fatalf("toast should expire:\n%s", chat.View())
	}
}

func TestVirtualTranscriptRefreshesCollapsedHeight(t *testing.T) {
	state := NewVirtualTranscriptState()
	est2, est30 := 2, 30
	items := []VirtualItem{
		{Key: "a", Node: "a1\na2", Estimate: &est2},
		{Key: "exp", Node: strings.Repeat("line\n", 29) + "line", Estimate: &est30},
		{Key: "b", Node: "b1\nb2\nb3\nb4\nb5", Estimate: intPtr(5)},
	}
	state.Render(items, 0, 10, nil, 80)

	items[1].Node = "line1\nline2"
	items[1].Estimate = intPtr(2)
	result := state.Render(items, 0, 10, nil, 80)
	if len(result.Lines) != 9 {
		t.Fatalf("collapsed frame has %d lines, want 9: %v", len(result.Lines), result.Lines)
	}
	if strings.Join(result.Lines, "\n") != "a1\na2\nline1\nline2\nb1\nb2\nb3\nb4\nb5" {
		t.Fatalf("collapsed lines = %v", result.Lines)
	}
}

func TestTUIChatCollapseKeepsTailVisible(t *testing.T) {
	t.Setenv("TNT_ALT_SCREEN", "1")
	t18SetLocale(t, i18n.LocaleEn)
	chat := NewTUIChat(TUIChatProps{Columns: 80, Rows: 12})
	chat.ShowIntroMessage = false
	chat.ChatHistory = t18Conversation(12)
	item := t18HistoryItem("assistant", "tool summary")
	item.Reasoning = &core.Reasoning{Text: "Check the directory first."}
	item.ToolCallStates = []core.ToolCallState{
		c192NamedToolState("c1", "List", "done", map[string]any{"path": "src"}),
	}
	chat.ChatHistory = append(chat.ChatHistory, item)

	frame := chat.View()
	row := -1
	for index, line := range strings.Split(frame, "\n") {
		if strings.Contains(stripANSIForWidth(line), "Thought") {
			row = index
			break
		}
	}
	if row < 0 {
		t.Fatalf("folded row missing:\n%s", frame)
	}
	chat.HandleTranscriptMouse(row, 2, "press")
	chat.HandleTranscriptMouse(row, 2, "release")
	if expanded := chat.View(); !strings.Contains(expanded, "Check the directory first.") {
		t.Fatalf("group did not expand:\n%s", expanded)
	}
	chat.HandleTranscriptMouse(row, 2, "press")
	chat.HandleTranscriptMouse(row, 2, "release")
	collapsed := chat.View()
	if !strings.Contains(collapsed, "Thought") {
		t.Fatalf("collapsed frame went blank:\n%s", collapsed)
	}
	if !strings.Contains(collapsed, "tool summary") {
		t.Fatalf("collapsed frame lost the tail:\n%s", collapsed)
	}
}
