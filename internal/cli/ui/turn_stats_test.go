package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

func TestFormatTokenArrows(t *testing.T) {
	cases := []struct {
		in, out int
		want    string
	}{
		{12400, 320, "↑ 12.4k ↓ 320"},
		{0, 320, "↓ 320"},
		{1200000, 1000, "↑ 1.2M ↓ 1k"},
		{0, 0, ""},
	}
	for _, tc := range cases {
		if got := FormatTokenArrows(tc.in, tc.out); got != tc.want {
			t.Fatalf("FormatTokenArrows(%d, %d) = %q, want %q", tc.in, tc.out, got, tc.want)
		}
	}
}

func TestUpdateTurnStatsSummary(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	chat := NewTUIChat(TUIChatProps{Columns: 100, Rows: 30})
	chat.now = func() time.Time { return now }
	chat.ResponseStartTime = now
	chat.IsWaitingForResponse = true
	chat.UpdateTurnStats()

	session.GetSessionManager().TrackUsage(0, core.Usage{PromptTokens: 12400, CompletionTokens: 320}, "chat", false, nil)

	now = now.Add(2 * time.Second)
	chat.StreamingText = strings.Repeat("a", 400)
	chat.UpdateTurnStats()
	if chat.StreamOutputTokens < 320 {
		t.Fatalf("streaming output = %d", chat.StreamOutputTokens)
	}
	if chat.StreamTokenRate <= 0 || chat.StreamInputTokens <= 0 {
		t.Fatalf("live stats = in %d rate %.1f", chat.StreamInputTokens, chat.StreamTokenRate)
	}

	now = now.Add(1 * time.Second)
	chat.IsWaitingForResponse = false
	chat.UpdateTurnStats()
	if !strings.Contains(chat.TurnSummary, "3s") || !strings.Contains(chat.TurnSummary, now.Format("15:04:05")) ||
		!strings.Contains(chat.TurnSummary, "↑ 12.4k ↓ 320") || !strings.Contains(chat.TurnSummary, "tok/s") {
		t.Fatalf("summary = %q", chat.TurnSummary)
	}
}
