// 自动压缩触发测试：无测量时按本地计数、有测量且前缀一致时信任 provider 上报、前缀变化则重新计数。
// 来源：extensions/cli/src/compaction/shouldAutoCompact.test.ts
package compaction_test

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

func testModel(contextLength, maxTokens float64) utils.ModelConfig {
	return utils.ModelConfig{
		Provider: "test",
		Model:    "test-model",
		DefaultCompletionOptions: &utils.ModelCompletionOptions{
			ContextLength: &contextLength,
			MaxTokens:     &maxTokens,
		},
	}
}

func hugeHistory(content string) []core.ChatHistoryItem {
	return []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "user", Content: content}, ContextItems: []core.ContextItemWithID{}},
		{Message: core.ChatMessage{Role: "assistant", Content: "acknowledged"}, ContextItems: []core.ContextItemWithID{}},
	}
}

func TestShouldAutoCompactAgainstMeasuredRequest(t *testing.T) {
	model := testModel(10_000, 1_000)
	huge := strings.Repeat("many words ", 5000) + "\n"
	measured := &compaction.MeasuredRequest{PromptTokens: 200, HistoryLength: 2, PrefixKey: "prefix-a"}

	t.Run("counts the whole history when nothing has been measured", func(t *testing.T) {
		if !compaction.ShouldAutoCompact(compaction.AutoCompactParams{
			ChatHistory: hugeHistory(huge),
			Model:       model,
		}) {
			t.Error("should auto compact without measurement")
		}
	})
	t.Run("trusts what the provider measured instead of counting it again", func(t *testing.T) {
		prefix := "prefix-a"
		if compaction.ShouldAutoCompact(compaction.AutoCompactParams{
			ChatHistory: hugeHistory(huge),
			Model:       model,
			Measured:    measured,
			PrefixKey:   &prefix,
		}) {
			t.Error("should trust measured tokens")
		}
	})
	t.Run("counts the whole history when the cache prefix has moved", func(t *testing.T) {
		prefix := "prefix-b"
		if !compaction.ShouldAutoCompact(compaction.AutoCompactParams{
			ChatHistory: hugeHistory(huge),
			Model:       model,
			Measured:    measured,
			PrefixKey:   &prefix,
		}) {
			t.Error("should recount when prefix changed")
		}
	})
}
