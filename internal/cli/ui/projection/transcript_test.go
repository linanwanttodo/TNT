// projection/transcript 的单元测试，逐条对应 TS 的 transcript.test.ts。
//
// 来源：extensions/cli/src/ui/projection/transcript.test.ts
package projection

import (
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func historyItem(partial core.ChatHistoryItem) core.ChatHistoryItem {
	item := core.ChatHistoryItem{
		Message: core.ChatMessage{Role: "user", Content: ""},
	}
	if partial.Message.Role != "" {
		item.Message = partial.Message
	}
	item.Hidden = partial.Hidden
	item.ToolCallStates = partial.ToolCallStates
	item.Reasoning = partial.Reasoning
	item.ConversationSummary = partial.ConversationSummary
	return item
}

func boolPtr(v bool) *bool { return &v }

func int64Ptr(v int64) *int64 { return &v }

func TestProjectMessage(t *testing.T) {
	t.Run("projects a user message as text with a bullet", func(t *testing.T) {
		row := ProjectMessage(historyItem(core.ChatHistoryItem{
			Message: core.ChatMessage{Role: "user", Content: "hello"},
		}), 0)
		want := &TranscriptRow{
			Kind:    "message",
			Key:     "user-0",
			Role:    "user",
			Content: "hello",
		}
		if !reflect.DeepEqual(row, want) {
			t.Fatalf("got %+v want %+v", row, want)
		}
	})

	t.Run("splits a legacy think block out of assistant text", func(t *testing.T) {
		row := ProjectMessage(historyItem(core.ChatHistoryItem{
			Message: core.ChatMessage{Role: "assistant", Content: "<think>looking</think>the answer"},
		}), 1)
		if row == nil || row.Kind != "message" || row.Role != "assistant" || row.Reasoning != "looking" || row.Content != "the answer" {
			t.Fatalf("got %+v", row)
		}
	})

	t.Run("prefers a typed reasoning value over a think block", func(t *testing.T) {
		row := ProjectMessage(historyItem(core.ChatHistoryItem{
			Message:   core.ChatMessage{Role: "assistant", Content: "<think>from text</think>the answer"},
			Reasoning: &core.Reasoning{Active: false, Text: "typed", StartAt: 0, EndAt: int64Ptr(1)},
		}), 2)
		if row == nil || row.Reasoning != "typed" || row.Content != "the answer" {
			t.Fatalf("got %+v", row)
		}
	})

	t.Run("projects a thinking message as reasoning without an answer", func(t *testing.T) {
		row := ProjectMessage(historyItem(core.ChatHistoryItem{
			Message: core.ChatMessage{Role: "thinking", Content: "considering"},
		}), 3)
		if row == nil || row.Kind != "message" || row.Role != "assistant" || row.Reasoning != "considering" || row.Content != "" {
			t.Fatalf("got %+v", row)
		}
	})

	t.Run("keeps tool states on the same row as the answer", func(t *testing.T) {
		toolStates := []core.ToolCallState{
			{
				ToolCallID: "call-1",
				ToolCall: core.ToolCall{
					ID:       "call-1",
					Type:     "function",
					Function: core.ToolCallFunction{Name: "Read", Arguments: "{}"},
				},
				Status:     "done",
				ParsedArgs: map[string]any{},
				Output:     []core.ContextItem{{Name: "result", Content: "body", Description: ""}},
			},
		}
		row := ProjectMessage(historyItem(core.ChatHistoryItem{
			Message:        core.ChatMessage{Role: "assistant", Content: "done"},
			ToolCallStates: toolStates,
		}), 4)
		if row == nil || row.Content != "done" || !reflect.DeepEqual(row.ToolStates, toolStates) {
			t.Fatalf("got %+v", row)
		}
	})

	t.Run("projects a compaction summary as its own row", func(t *testing.T) {
		row := ProjectMessage(historyItem(core.ChatHistoryItem{ConversationSummary: "earlier work"}), 5)
		want := &TranscriptRow{Kind: "compaction", Key: "compaction-5", Summary: "earlier work"}
		if !reflect.DeepEqual(row, want) {
			t.Fatalf("got %+v want %+v", row, want)
		}
	})

	t.Run("drops an empty system message but keeps a populated one", func(t *testing.T) {
		if row := ProjectMessage(historyItem(core.ChatHistoryItem{
			Message: core.ChatMessage{Role: "system", Content: ""},
		}), 6); row != nil {
			t.Fatalf("expected nil, got %+v", row)
		}
		row := ProjectMessage(historyItem(core.ChatHistoryItem{
			Message: core.ChatMessage{Role: "system", Content: "rules"},
		}), 7)
		if row == nil || row.Kind != "system" || row.Content != "rules" {
			t.Fatalf("got %+v", row)
		}
	})
}

func TestToolStateSignature(t *testing.T) {
	states := []core.ToolCallState{
		{
			ToolCallID: "call-1",
			ToolCall: core.ToolCall{
				ID:       "call-1",
				Type:     "function",
				Function: core.ToolCallFunction{Name: "Read", Arguments: "{}"},
			},
			Status:     "done",
			ParsedArgs: map[string]any{},
			Output:     []core.ContextItem{{Name: "result", Content: "12345", Description: ""}},
		},
	}
	if got := ToolStateSignature(states); !strings.Contains(got, ":5;") {
		t.Fatalf("signature missing output count: %q", got)
	}
}

func TestFormatMessageContentForDisplayAttachments(t *testing.T) {
	content := []any{
		map[string]any{"type": "text", "text": "see "},
		map[string]any{
			"type": "attachment",
			"attachment": map[string]any{
				"kind": "image", "ref": "abc", "mime": "image/png", "size": 10, "name": "shot.png",
			},
		},
		map[string]any{"type": "text", "text": " and "},
		map[string]any{
			"type": "attachment",
			"attachment": map[string]any{
				"kind": "image", "ref": "def", "mime": "image/png", "size": 10,
			},
		},
		map[string]any{"type": "imageUrl", "imageUrl": map[string]any{"url": "data:image/png;base64,x"}},
		map[string]any{
			"type": "attachment",
			"attachment": map[string]any{
				"kind": "file", "ref": "ghi", "mime": "application/pdf", "size": 10, "name": "doc.pdf",
			},
		},
	}
	want := "see [Image: shot.png] and [Image #2][Image #3][File: doc.pdf]"
	if got := FormatMessageContentForDisplay(content); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
