// 冷缓存微压缩测试：请求前清空旧轮次工具结果，热缓存保持原样。
//
// 来源：extensions/cli/src/stream/streamChatResponse.microCompact.test.ts
package stream_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/compaction"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

func microCompactOptions(model schemas.ModelConfig) stream.CompactionHelperOptions {
	return stream.CompactionHelperOptions{
		Model:         model,
		IsHeadless:    true,
		SystemMessage: "system",
	}
}

func microCompactHistory() []core.ChatHistoryItem {
	return []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "user", Content: "first question"}},
		{Message: core.ChatMessage{Role: "tool", ToolCallID: "call_1", Content: strings.Repeat("x", 5000)}},
		{Message: core.ChatMessage{Role: "assistant", Content: "an answer"}},
		{Message: core.ChatMessage{Role: "user", Content: "second question"}},
		{Message: core.ChatMessage{Role: "tool", ToolCallID: "call_2", Content: strings.Repeat("x", 5000)}},
	}
}

func TestHandlePreApiCompactionColdCacheClearsEarlierTurn(t *testing.T) {
	previous, existed := os.LookupEnv("TNT_CACHE_GAP_MS")
	t.Cleanup(func() {
		if existed {
			_ = os.Setenv("TNT_CACHE_GAP_MS", previous)
		} else {
			_ = os.Unsetenv("TNT_CACHE_GAP_MS")
		}
		compaction.ForgetLastRequest()
	})
	if err := os.Setenv("TNT_CACHE_GAP_MS", "1"); err != nil {
		t.Fatal(err)
	}
	compaction.ForgetLastRequest()
	compaction.NoteRequestSent(nowMillisForTest() - 60_000)

	model := schemas.ModelConfig{
		Provider: "anthropic",
		Name:     "test-model",
		Model:    "test-model",
		DefaultCompletionOptions: &schemas.CompletionOptions{
			ContextLength: float64Ptr(200_000),
			MaxTokens:     float64Ptr(4096),
		},
	}
	result, err := stream.HandlePreApiCompaction(context.Background(), microCompactHistory(), microCompactOptions(model))
	if err != nil {
		t.Fatalf("pre-api compaction failed: %v", err)
	}
	if result.WasCompacted {
		t.Fatal("micro compaction should not report a full compaction")
	}
	if len(result.ChatHistory) != 5 {
		t.Fatalf("history length = %d, want 5", len(result.ChatHistory))
	}
	if result.ChatHistory[1].Message.Content != stream.EVICTION_PLACEHOLDER {
		t.Fatalf("old tool result = %v", result.ChatHistory[1].Message.Content)
	}
	if result.ChatHistory[4].Message.Content != strings.Repeat("x", 5000) {
		t.Fatalf("latest tool result changed")
	}
}

func TestHandlePreApiCompactionLeavesWarmHistoryUntouched(t *testing.T) {
	previous, existed := os.LookupEnv("TNT_CACHE_GAP_MS")
	t.Cleanup(func() {
		if existed {
			_ = os.Setenv("TNT_CACHE_GAP_MS", previous)
		} else {
			_ = os.Unsetenv("TNT_CACHE_GAP_MS")
		}
		compaction.ForgetLastRequest()
	})
	if err := os.Setenv("TNT_CACHE_GAP_MS", "1"); err != nil {
		t.Fatal(err)
	}
	compaction.ForgetLastRequest()

	model := schemas.ModelConfig{
		Provider: "anthropic",
		Name:     "test-model",
		Model:    "test-model",
		DefaultCompletionOptions: &schemas.CompletionOptions{
			ContextLength: float64Ptr(200_000),
			MaxTokens:     float64Ptr(4096),
		},
	}
	before := microCompactHistory()
	result, err := stream.HandlePreApiCompaction(context.Background(), before, microCompactOptions(model))
	if err != nil {
		t.Fatalf("pre-api compaction failed: %v", err)
	}
	if len(result.ChatHistory) != len(before) {
		t.Fatalf("history length = %d, want %d", len(result.ChatHistory), len(before))
	}
	for i := range before {
		if result.ChatHistory[i].Message.Content != before[i].Message.Content {
			t.Fatalf("history[%d] changed", i)
		}
	}
}
