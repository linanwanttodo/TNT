package ui

import (
	"strings"
	"testing"
	"time"

	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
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

func TestTurnSummaryAttachesToFinishedAssistantMessage(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	chat := NewTUIChat(TUIChatProps{Columns: 100, Rows: 30})
	chat.now = func() time.Time { return now }
	chat.ChatHistory = []core.ChatHistoryItem{{
		MessageID: "msg-assistant",
		Message:   core.ChatMessage{Role: "assistant", Content: "answer"},
	}}
	chat.ResponseStartTime = now
	chat.IsWaitingForResponse = true
	chat.UpdateTurnStats()
	session.GetSessionManager().TrackUsage(0, core.Usage{PromptTokens: 100, CompletionTokens: 50}, "chat", false, nil)
	now = now.Add(2 * time.Second)
	chat.IsWaitingForResponse = false
	chat.UpdateTurnStats()
	if summary := chat.turnSummaries["msg-assistant"]; !strings.Contains(summary, "2s") {
		t.Fatalf("summary for assistant message = %q", summary)
	}
	// 下一条用户消息到来后，旧回复尾部的统计行仍留在转录里。
	chat.ChatHistory = append(chat.ChatHistory, core.ChatHistoryItem{
		MessageID: "msg-user",
		Message:   core.ChatMessage{Role: "user", Content: "next"},
	})
	found := false
	for _, item := range chat.historyItems() {
		if strings.Contains(item.Node, "tok/s") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("transcript lost the previous assistant message summary")
	}
}

func TestViewPadsEveryLineToTerminalWidth(t *testing.T) {
	chat := NewTUIChat(TUIChatProps{Columns: 90, Rows: 24})
	chat.ChatHistory = []core.ChatHistoryItem{{
		Message: core.ChatMessage{Role: "assistant", Content: "short line"},
	}}
	for _, line := range strings.Split(chat.View(), "\n") {
		if width := uiutils.GetCachedStringWidth(line); width != 90 {
			t.Fatalf("line width = %d, want 90: %q", width, line)
		}
	}
}
