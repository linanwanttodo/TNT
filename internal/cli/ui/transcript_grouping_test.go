package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func toolOnlyAssistant(id string) core.ChatHistoryItem {
	return core.ChatHistoryItem{
		MessageID: id,
		Message:   core.ChatMessage{Role: "assistant"},
		ToolCallStates: []core.ToolCallState{{
			ToolCallID: id + "-call",
			Status:     "done",
			ToolCall: core.ToolCall{ID: id + "-call", Type: "function", Function: core.ToolCallFunction{
				Name:      "Read",
				Arguments: `{"file_path":"a.go"}`,
			}},
		}},
	}
}

func TestHistoryItemsAggregatesConsecutiveToolRounds(t *testing.T) {
	chat := NewTUIChat(TUIChatProps{Columns: 100, Rows: 30})
	withReasoning := func(item core.ChatHistoryItem) core.ChatHistoryItem {
		end := int64(1000)
		item.Reasoning = &core.Reasoning{Text: "thinking", StartAt: 0, EndAt: &end}
		return item
	}
	chat.ChatHistory = []core.ChatHistoryItem{
		withReasoning(toolOnlyAssistant("m1")),
		withReasoning(toolOnlyAssistant("m2")),
		withReasoning(toolOnlyAssistant("m3")),
	}
	segments := 0
	for _, item := range chat.historyItems() {
		if strings.HasPrefix(item.Key, "tool-segment-") {
			segments++
			if strings.Count(item.Node, "Thought") > 1 {
				t.Fatalf("segment repeated thinking lines:\n%s", item.Node)
			}
		}
		if strings.HasPrefix(item.Key, "h:") {
			t.Fatalf("tool-only rounds leaked as individual items: %s", item.Key)
		}
	}
	if segments != 1 {
		t.Fatalf("tool rounds produced %d segments, want 1", segments)
	}
}

