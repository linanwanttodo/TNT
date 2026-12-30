// 启动时是否排队初始提示的 parity 测试。
// 来源：extensions/cli/src/commands/serve.initialPrompt.test.ts
package commands

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestShouldQueueInitialPrompt(t *testing.T) {
	systemOnly := []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "system", Content: "sys"}, ContextItems: []core.ContextItemWithID{}},
	}
	withConversation := []core.ChatHistoryItem{
		systemOnly[0],
		{Message: core.ChatMessage{Role: "user", Content: "hi"}, ContextItems: []core.ContextItemWithID{}},
		{Message: core.ChatMessage{Role: "assistant", Content: "hello"}, ContextItems: []core.ContextItemWithID{}},
	}

	t.Run("returns false when no prompt is provided", func(t *testing.T) {
		if ShouldQueueInitialPrompt(nil, nil) {
			t.Fatal("expected false for nil prompt")
		}
		empty := ""
		if ShouldQueueInitialPrompt(nil, &empty) {
			t.Fatal("expected false for empty prompt")
		}
	})

	t.Run("returns true when prompt exists and only system history is present", func(t *testing.T) {
		prompt := "prompt"
		if !ShouldQueueInitialPrompt(nil, &prompt) {
			t.Fatal("expected true for empty history + prompt")
		}
		if !ShouldQueueInitialPrompt(systemOnly, &prompt) {
			t.Fatal("expected true for system-only history + prompt")
		}
	})

	t.Run("returns false when prompt exists but conversation already has non-system messages", func(t *testing.T) {
		prompt := "prompt"
		if ShouldQueueInitialPrompt(withConversation, &prompt) {
			t.Fatal("expected false with existing conversation")
		}
	})
}
