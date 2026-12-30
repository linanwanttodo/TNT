// 仅屏幕输出的斜杠结果测试：输出锚定在转录里、不动历史、普通输出仍进历史、
// 新会话会丢弃旧的屏幕提示。
//
// 来源：extensions/cli/src/ui/hooks/useChat.localOnly.test.ts
package hooks

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
	"github.com/linanwanttodo/TNT/internal/core"
)

func TestLocalOnlyAnchorsOutputInTranscriptAndLeavesHistoryUntouched(t *testing.T) {
	ui.ClearSessionNotices()
	history := []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "user", Content: "keep me"}, ContextItems: []core.ContextItemWithID{}},
	}
	setCalls := 0
	setter := func(updater func(prev []core.ChatHistoryItem) []core.ChatHistoryItem) {
		setCalls++
	}

	next := ProcessSlashCommandResult(ProcessSlashCommandResultOptions{
		Result: SlashCommandResult{
			LocalOnly: true,
			Output:    "Server started on http://localhost:3000",
		},
		ChatHistory:    history,
		SetChatHistory: setter,
	})

	if next != nil {
		t.Fatalf("expected nil new input, got %q", *next)
	}
	if setCalls != 0 {
		t.Fatalf("expected setChatHistory not called, got %d", setCalls)
	}
	notices := ui.GetSessionNotices()
	if len(notices) != 1 {
		t.Fatalf("expected 1 notice, got %+v", notices)
	}
	if notices[0].Text != "Server started on http://localhost:3000" || notices[0].HistoryLength != 1 {
		t.Fatalf("unexpected notice: %+v", notices[0])
	}
	if notices[0].ID <= 0 {
		t.Fatalf("expected numeric notice id, got %d", notices[0].ID)
	}
	ui.ClearSessionNotices()
}

func TestLocalOnlyStillWritesOrdinaryOutputToHistory(t *testing.T) {
	ui.ClearSessionNotices()
	recorder := newHistoryRecorder([]core.ChatHistoryItem{})

	ProcessSlashCommandResult(ProcessSlashCommandResultOptions{
		Result:         SlashCommandResult{Output: "Available subagents"},
		ChatHistory:    []core.ChatHistoryItem{},
		SetChatHistory: recorder.setter(),
	})

	if len(recorder.snapshots) != 1 {
		t.Fatalf("expected one setChatHistory update, got %d", len(recorder.snapshots))
	}
	if len(ui.GetSessionNotices()) != 0 {
		t.Fatalf("expected no notices, got %+v", ui.GetSessionNotices())
	}
}

func TestLocalOnlyDropsScreenRowsWhenNewSessionStarts(t *testing.T) {
	ui.ClearSessionNotices()
	recorder := newHistoryRecorder([]core.ChatHistoryItem{})
	ProcessSlashCommandResult(ProcessSlashCommandResultOptions{
		Result:         SlashCommandResult{LocalOnly: true, Output: "URL from the previous session"},
		ChatHistory:    []core.ChatHistoryItem{},
		SetChatHistory: recorder.setter(),
	})
	if len(ui.GetSessionNotices()) != 1 {
		t.Fatalf("expected 1 notice, got %d", len(ui.GetSessionNotices()))
	}

	ProcessSlashCommandResult(ProcessSlashCommandResultOptions{
		Result:         SlashCommandResult{Clear: true},
		ChatHistory:    []core.ChatHistoryItem{},
		SetChatHistory: recorder.setter(),
	})

	if len(ui.GetSessionNotices()) != 0 {
		t.Fatalf("expected notices cleared, got %+v", ui.GetSessionNotices())
	}
}
