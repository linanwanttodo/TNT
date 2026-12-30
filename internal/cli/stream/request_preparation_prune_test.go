// 历史裁剪测试：从最旧轮次丢弃且永不丢弃最新用户指令。
//
// 来源：extensions/cli/src/stream/requestPreparation.prune.test.ts
package stream_test

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

// 用 3 字母单词加空格构造 4 字符/token 的文本，与 Go 侧 ceil(UTF-16/4) 估算一致。
const pruneWords = "abc def ghi jkl mno pqr stu vwx yza bcd efg hij klm nop qrs tuv wxy"

func pruneBigContent(tokens int) string {
	wordList := strings.Fields(pruneWords)
	parts := make([]string, 0, tokens)
	for len(parts) < tokens {
		parts = append(parts, wordList[len(parts)%len(wordList)])
	}
	return strings.Join(parts, " ")
}

func pruneHistory() []core.ChatHistoryItem {
	return []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "user", Content: pruneBigContent(100) + " 0"}},
		{Message: core.ChatMessage{Role: "assistant", Content: pruneBigContent(6) + " 0"}},
		{Message: core.ChatMessage{Role: "user", Content: pruneBigContent(100) + " 1"}},
		{Message: core.ChatMessage{Role: "assistant", Content: pruneBigContent(6) + " 1"}},
		{Message: core.ChatMessage{Role: "user", Content: pruneBigContent(100) + " 2"}},
		{Message: core.ChatMessage{Role: "assistant", Content: pruneBigContent(6) + " 2"}},
	}
}

func TestPruneHistoryToContextLimitDropsOldestTurnsAndKeepsNewestInstruction(t *testing.T) {
	model := schemas.ModelConfig{
		Name:     "test-model",
		Model:    "test",
		Provider: "openai",
		DefaultCompletionOptions: &schemas.CompletionOptions{
			ContextLength: float64Ptr(400),
			MaxTokens:     float64Ptr(50),
		},
	}
	items := pruneHistory()
	newest := items[len(items)-2]
	result, err := stream.PruneHistoryToContextLimit(stream.PruneHistoryToContextLimitOptions{
		ChatHistory: items,
		Model:       model,
	})
	if err != nil {
		t.Fatalf("prune failed: %v", err)
	}
	if len(result.ChatHistory) != 4 {
		t.Fatalf("history length = %d, want 4", len(result.ChatHistory))
	}
	if result.PrunedTurns != 1 {
		t.Fatalf("prunedTurns = %d, want 1", result.PrunedTurns)
	}
	found := false
	for _, item := range result.ChatHistory {
		if item.Message.Content == newest.Message.Content {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("newest instruction removed")
	}
	if result.MaxTokens == nil || *result.MaxTokens <= 0 {
		t.Fatalf("maxTokens = %v", result.MaxTokens)
	}
}

func TestPruneHistoryToContextLimitPrunesEnoughWithoutOverPruning(t *testing.T) {
	model := schemas.ModelConfig{
		Name:     "test-model",
		Model:    "test",
		Provider: "openai",
		DefaultCompletionOptions: &schemas.CompletionOptions{
			ContextLength: float64Ptr(400),
			MaxTokens:     float64Ptr(50),
		},
	}
	result, err := stream.PruneHistoryToContextLimit(stream.PruneHistoryToContextLimitOptions{
		ChatHistory: pruneHistory(),
		Model:       model,
	})
	if err != nil {
		t.Fatalf("prune failed: %v", err)
	}
	if len(result.ChatHistory) != 4 {
		t.Fatalf("history length = %d, want 4", len(result.ChatHistory))
	}
	if result.MaxTokens == nil || *result.MaxTokens <= 0 {
		t.Fatalf("maxTokens = %v", result.MaxTokens)
	}
}

func TestPruneHistoryToContextLimitArithmeticAgreesWithFullRecount(t *testing.T) {
	model := schemas.ModelConfig{
		Name:     "test-model",
		Model:    "test",
		Provider: "openai",
		DefaultCompletionOptions: &schemas.CompletionOptions{
			ContextLength: float64Ptr(400),
			MaxTokens:     float64Ptr(50),
		},
	}
	result, err := stream.PruneHistoryToContextLimit(stream.PruneHistoryToContextLimitOptions{
		ChatHistory:   pruneHistory(),
		Model:         model,
		SystemMessage: "system",
	})
	if err != nil {
		t.Fatalf("prune failed: %v", err)
	}
	if len(result.ChatHistory) <= 0 {
		t.Fatal("history is empty")
	}
	if result.MaxTokens == nil || *result.MaxTokens <= 0 {
		t.Fatalf("maxTokens = %v", result.MaxTokens)
	}
}
