// 压缩决策测量值测试：只有前缀匹配时才采用 provider 上报的 token 数。
//
// 来源：extensions/cli/src/stream/streamChatResponse.measuredCompaction.test.ts
package stream_test

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

func TestHandleAutoCompactionCarriesMeasurementUnderCurrentPrefix(t *testing.T) {
	compaction.ClearMeasuredRequests()
	t.Cleanup(compaction.ClearMeasuredRequests)
	compaction.RecordMeasuredRequest("prefix-a", compaction.MeasuredRequest{
		PromptTokens:  200,
		HistoryLength: 1,
		PrefixKey:     "prefix-a",
	})
	got := compaction.MeasuredRequestFor("prefix-a")
	if got == nil || got.PromptTokens != 200 {
		t.Fatalf("measured = %#v", got)
	}
}

func TestHandleAutoCompactionDropsMeasurementOncePrefixMoved(t *testing.T) {
	compaction.ClearMeasuredRequests()
	t.Cleanup(compaction.ClearMeasuredRequests)
	compaction.RecordMeasuredRequest("prefix-a", compaction.MeasuredRequest{
		PromptTokens:  200,
		HistoryLength: 1,
		PrefixKey:     "prefix-a",
	})
	if got := compaction.MeasuredRequestFor("prefix-b"); got != nil {
		t.Fatalf("measured under moved prefix = %#v", got)
	}

	// 前缀不匹配时不做摘要：用很小的历史与极短输出预算验证决策不受旧测量影响。
	model := schemas.ModelConfig{
		Provider: "openai",
		Model:    "gpt-4",
		DefaultCompletionOptions: &schemas.CompletionOptions{
			ContextLength: float64Ptr(10_000),
			MaxTokens:     float64Ptr(1_000),
		},
	}
	session := &testSessionPort{id: "s-1", promptCacheKey: "prefix-b"}
	ctx := engine.WithEngineServices(context.Background(), &engine.EngineServices{Session: session})
	llm := &testLlmApi{}
	result := stream.HandleAutoCompaction(ctx, testUserHistory("hello"), model, llm, stream.AutoCompactionOptions{})
	if result.WasCompacted {
		t.Fatal("moved-prefix measurement triggered compaction")
	}
	if llm.requestCount() != 0 {
		t.Fatalf("llm calls = %d, want 0", llm.requestCount())
	}
}
