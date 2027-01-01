// 编辑消息选择器测试：空历史/仅助手历史、用户消息列表与过滤、操作提示、
// 预览截断与多行首行显示、非字符串内容优雅处理。
//
// 来源：extensions/cli/src/ui/EditMessageSelector.test.tsx
package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func tnt250CreateMockChatHistory(count int) []core.ChatHistoryItem {
	history := make([]core.ChatHistoryItem, 0, count)
	for i := 0; i < count; i++ {
		if i%2 == 0 {
			history = append(history, core.ChatHistoryItem{
				Message:      core.ChatMessage{Role: "user", Content: fmt.Sprintf("User message %d", i+1)},
				ContextItems: []core.ContextItemWithID{},
			})
		} else {
			history = append(history, core.ChatHistoryItem{
				Message:      core.ChatMessage{Role: "assistant", Content: fmt.Sprintf("Assistant message %d", i+1)},
				ContextItems: []core.ContextItemWithID{},
			})
		}
	}
	return history
}

func tnt250EditView(history []core.ChatHistoryItem) string {
	model := NewEditMessageSelectorModel(EditMessageSelectorOptions{
		ChatHistory: history,
		OnEdit:      func(int, string) {},
		OnExit:      func() {},
	})
	return model.View().Content
}

func TestTNT250EditMessageSelector(t *testing.T) {
	t.Run("renders no user messages when chat history is empty", func(t *testing.T) {
		if view := tnt250EditView([]core.ChatHistoryItem{}); !strings.Contains(view, "No user messages to edit") {
			t.Fatalf("view:\n%s", view)
		}
	})

	t.Run("renders no user messages when chat history has only assistant messages", func(t *testing.T) {
		history := []core.ChatHistoryItem{{Message: core.ChatMessage{Role: "assistant", Content: "Hello"}, ContextItems: []core.ContextItemWithID{}}}
		if view := tnt250EditView(history); !strings.Contains(view, "No user messages to edit") {
			t.Fatalf("view:\n%s", view)
		}
	})

	t.Run("renders user messages list", func(t *testing.T) {
		view := tnt250EditView(tnt250CreateMockChatHistory(4))
		for _, want := range []string{"Message 1:", "Message 2:", "User message 1", "User message 3"} {
			if !strings.Contains(view, want) {
				t.Fatalf("view missing %q:\n%s", want, view)
			}
		}
	})

	t.Run("filters out non-user messages", func(t *testing.T) {
		history := []core.ChatHistoryItem{
			{Message: core.ChatMessage{Role: "user", Content: "User 1"}},
			{Message: core.ChatMessage{Role: "assistant", Content: "Assistant 1"}},
			{Message: core.ChatMessage{Role: "system", Content: "System 1"}},
			{Message: core.ChatMessage{Role: "user", Content: "User 2"}},
		}
		view := tnt250EditView(history)
		for _, want := range []string{"User 1", "User 2"} {
			if !strings.Contains(view, want) {
				t.Fatalf("view missing %q:\n%s", want, view)
			}
		}
		for _, unwanted := range []string{"Assistant 1", "System 1"} {
			if strings.Contains(view, unwanted) {
				t.Fatalf("view should not contain %q:\n%s", unwanted, view)
			}
		}
	})

	t.Run("shows instruction text in selection mode", func(t *testing.T) {
		view := tnt250EditView(tnt250CreateMockChatHistory(2))
		for _, want := range []string{"↑/↓ to navigate", "Enter to edit", "Esc to exit"} {
			if !strings.Contains(view, want) {
				t.Fatalf("view missing %q:\n%s", want, view)
			}
		}
	})

	t.Run("truncates long messages in preview", func(t *testing.T) {
		long := strings.Repeat("a", 100)
		history := []core.ChatHistoryItem{{Message: core.ChatMessage{Role: "user", Content: long}}}
		view := tnt250EditView(history)
		if !strings.Contains(view, "...") {
			t.Fatalf("view missing truncation indicator:\n%s", view)
		}
		if strings.Contains(view, long) {
			t.Fatalf("view should not contain full long message:\n%s", view)
		}
	})

	t.Run("shows only first line in multiline message preview", func(t *testing.T) {
		history := []core.ChatHistoryItem{{Message: core.ChatMessage{Role: "user", Content: "First line\nSecond line\nThird line"}}}
		view := tnt250EditView(history)
		if !strings.Contains(view, "First line") {
			t.Fatalf("view missing First line:\n%s", view)
		}
		if strings.Contains(view, "Second line") {
			t.Fatalf("view should not contain Second line:\n%s", view)
		}
	})

	t.Run("handles message parts array", func(t *testing.T) {
		history := []core.ChatHistoryItem{{
			Message: core.ChatMessage{
				Role:    "user",
				Content: []any{map[string]any{"type": "text", "text": "Hello"}, map[string]any{"type": "text", "text": " world"}},
			},
		}}
		view := tnt250EditView(history)
		if view == "" {
			t.Fatal("view should be defined for message parts array")
		}
	})
}
