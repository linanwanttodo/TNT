// /clear 命令处理测试：调用 onClear、以系统消息开启新会话、保留系统消息、
// 空历史时传空切片。
//
// 来源：extensions/cli/src/ui/hooks/useChat.clear.test.ts
package hooks

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	coreSession "github.com/linanwanttodo/TNT/internal/core/session"
)

// historyRecorder 记录 SetChatHistory 每次调用的结果。
type historyRecorder struct {
	current   []core.ChatHistoryItem
	snapshots [][]core.ChatHistoryItem
}

func newHistoryRecorder(initial []core.ChatHistoryItem) *historyRecorder {
	return &historyRecorder{current: initial}
}

func (r *historyRecorder) setter() SetChatHistory {
	return func(updater func(prev []core.ChatHistoryItem) []core.ChatHistoryItem) {
		next := updater(r.current)
		r.current = next
		r.snapshots = append(r.snapshots, next)
	}
}

func unifiedHistory(entries []map[string]any) []core.ChatHistoryItem {
	history := make([]core.ChatHistoryItem, 0, len(entries))
	for _, entry := range entries {
		role, _ := entry["role"].(string)
		content, _ := entry["content"].(string)
		history = append(history, core.ChatHistoryItem{
			Message:      core.ChatMessage{Role: role, Content: content},
			ContextItems: []core.ContextItemWithID{},
		})
	}
	return history
}

func TestClearCommandCallsOnClearAndResetsHistory(t *testing.T) {
	chatHistory := unifiedHistory([]map[string]any{
		{"role": "system", "content": "You are a helpful assistant"},
		{"role": "user", "content": "Hello"},
		{"role": "assistant", "content": "Hi there!"},
	})
	recorder := newHistoryRecorder(chatHistory)
	onClearCalls := 0

	result := ProcessSlashCommandResult(ProcessSlashCommandResultOptions{
		Result:         SlashCommandResult{Clear: true, Output: "Chat history cleared"},
		ChatHistory:    chatHistory,
		SetChatHistory: recorder.setter(),
		OnClear:        func() { onClearCalls++ },
	})

	if result != nil {
		t.Fatalf("expected nil new input, got %q", *result)
	}
	if onClearCalls != 1 {
		t.Fatalf("expected onClear once, got %d", onClearCalls)
	}
	// 新会话以系统消息开启。
	current := coreSession.GetCurrentSession()
	if len(current.History) != 1 || current.History[0].Message.Role != "system" {
		t.Fatalf("expected new session with system message, got %+v", current.History)
	}
	// 第一次 setChatHistory 是系统消息，第二次是清除提示。
	if len(recorder.snapshots) < 2 {
		t.Fatalf("expected 2 setChatHistory calls before clear message, got %d", len(recorder.snapshots))
	}
	first := recorder.snapshots[0]
	if len(first) != 1 || first[0].Message.Role != "system" || first[0].Message.Content != "You are a helpful assistant" {
		t.Fatalf("expected system message preserved, got %+v", first)
	}
	last := recorder.snapshots[len(recorder.snapshots)-1]
	if len(last) != 1 || last[0].Message.Content != "Chat history cleared" {
		t.Fatalf("expected cleared output message, got %+v", last)
	}
}

func TestClearCommandWithoutOnClear(t *testing.T) {
	chatHistory := unifiedHistory([]map[string]any{
		{"role": "system", "content": "You are a helpful assistant"},
		{"role": "user", "content": "Hello"},
	})
	recorder := newHistoryRecorder(chatHistory)

	ProcessSlashCommandResult(ProcessSlashCommandResultOptions{
		Result:         SlashCommandResult{Clear: true},
		ChatHistory:    chatHistory,
		SetChatHistory: recorder.setter(),
	})

	current := coreSession.GetCurrentSession()
	if len(current.History) != 1 || current.History[0].Message.Role != "system" {
		t.Fatalf("expected new session with system message, got %+v", current.History)
	}
	if len(recorder.snapshots) == 0 || len(recorder.snapshots[0]) != 1 {
		t.Fatalf("expected history reset with system message, got %+v", recorder.snapshots)
	}
}

func TestClearCommandPreservesSystemMessage(t *testing.T) {
	chatHistory := unifiedHistory([]map[string]any{
		{"role": "system", "content": "Custom system message"},
		{"role": "user", "content": "Test message"},
		{"role": "assistant", "content": "Test response"},
	})
	systemItem := chatHistory[0]
	recorder := newHistoryRecorder(chatHistory)
	onClearCalls := 0

	ProcessSlashCommandResult(ProcessSlashCommandResultOptions{
		Result:         SlashCommandResult{Clear: true},
		ChatHistory:    chatHistory,
		SetChatHistory: recorder.setter(),
		OnClear:        func() { onClearCalls++ },
	})

	current := coreSession.GetCurrentSession()
	if len(current.History) != 1 || current.History[0].Message.Content != systemItem.Message.Content {
		t.Fatalf("expected custom system message kept, got %+v", current.History)
	}
	if len(recorder.snapshots) == 0 || len(recorder.snapshots[0]) != 1 {
		t.Fatalf("expected only system message in history")
	}
	if onClearCalls != 1 {
		t.Fatalf("expected onClear once, got %d", onClearCalls)
	}
}

func TestClearCommandWithEmptyHistory(t *testing.T) {
	chatHistory := unifiedHistory(nil)
	recorder := newHistoryRecorder(chatHistory)
	onClearCalls := 0

	ProcessSlashCommandResult(ProcessSlashCommandResultOptions{
		Result:         SlashCommandResult{Clear: true},
		ChatHistory:    chatHistory,
		SetChatHistory: recorder.setter(),
		OnClear:        func() { onClearCalls++ },
	})

	current := coreSession.GetCurrentSession()
	if len(current.History) != 0 {
		t.Fatalf("expected empty new session history, got %+v", current.History)
	}
	if len(recorder.snapshots) == 0 || len(recorder.snapshots[0]) != 0 {
		t.Fatalf("expected empty history set")
	}
	if onClearCalls != 1 {
		t.Fatalf("expected onClear once, got %d", onClearCalls)
	}
}
