// 上下文裁剪输出下限测试：裁剪须恢复可用的输出预算，否则显式失败。
//
// 来源：extensions/cli/src/stream/requestPreparation.outputFloor.test.ts
package stream_test

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

func float64Ptr(v float64) *float64 { return &v }

func TestPruneHistoryToContextLimitOutputFloor(t *testing.T) {
	model := schemas.ModelConfig{
		Name:     "test-model",
		Model:    "test",
		Provider: "openai",
		DefaultCompletionOptions: &schemas.CompletionOptions{
			ContextLength: float64Ptr(10_000),
			MaxTokens:     float64Ptr(4_096),
		},
	}
	item := func(role string, tokens int) core.ChatHistoryItem {
		return core.ChatHistoryItem{
			Message: core.ChatMessage{Role: role, Content: strings.Repeat("word ", tokens)},
		}
	}

	t.Run("prunes old turns to restore a viable output budget", func(t *testing.T) {
		history := []core.ChatHistoryItem{
			item("user", 4500),
			item("assistant", 100),
			item("user", 4500),
			item("assistant", 100),
			item("user", 100),
		}
		result, err := stream.PruneHistoryToContextLimit(stream.PruneHistoryToContextLimitOptions{
			ChatHistory: history,
			Model:       model,
		})
		if err != nil {
			t.Fatalf("prune failed: %v", err)
		}
		if result.PrunedTurns <= 0 {
			t.Fatalf("pruned turns = %d, want > 0", result.PrunedTurns)
		}
		if result.MaxTokens == nil || *result.MaxTokens < stream.MinViableOutputTokens {
			t.Fatalf("max tokens = %v, want >= %d", result.MaxTokens, stream.MinViableOutputTokens)
		}
	})

	t.Run("fails loudly when even pruning cannot free the floor", func(t *testing.T) {
		history := []core.ChatHistoryItem{item("user", 9500)}
		_, err := stream.PruneHistoryToContextLimit(stream.PruneHistoryToContextLimitOptions{
			ChatHistory: history,
			Model:       model,
		})
		if err == nil {
			t.Fatal("expected error")
		}
		if !strings.Contains(err.Error(), "below the 1024-token minimum") {
			t.Fatalf("error = %q", err.Error())
		}
	})
}
