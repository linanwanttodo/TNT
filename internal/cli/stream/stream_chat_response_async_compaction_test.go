// 后台压缩测试：越过准备比例先摘要、触发点直接换上并保留新尾部，取消后回到 idle。
//
// 来源：extensions/cli/src/stream/streamChatResponse.asyncCompaction.test.ts
package stream_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func asyncCompactionHistory() []core.ChatHistoryItem {
	return []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "system", Content: "sys"}},
		{Message: core.ChatMessage{Role: "user", Content: "u1 " + strings.Repeat("history details ", 100)}},
		{Message: core.ChatMessage{Role: "assistant", Content: "a1 " + strings.Repeat("history details ", 100)}},
		{Message: core.ChatMessage{Role: "user", Content: "u2 " + strings.Repeat("history details ", 100)}},
		{Message: core.ChatMessage{Role: "assistant", Content: "a2 " + strings.Repeat("history details ", 100)}},
		{Message: core.ChatMessage{Role: "user", Content: "u3 " + strings.Repeat("history details ", 100)}},
	}
}

func delayedSummaryLLM() *testLlmApi {
	return &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		time.Sleep(20 * time.Millisecond)
		return testStreamOf(testContentChunk(validCompactionSummary))
	}}
}

func waitForAsyncStatus(ctx context.Context, session *testSessionPort, want compaction.AsyncCompactionStatus) bool {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if stream.GetAsyncCompactionStatus(ctx).Status == want {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func TestAsyncCompactionPreparesThenSwapsWithTail(t *testing.T) {
	compaction.ClearMeasuredRequests()
	t.Cleanup(compaction.ClearMeasuredRequests)
	history := asyncCompactionHistory()
	session := &testSessionPort{id: "async-compact", promptCacheKey: "async-compact", history: history}
	ctx := engine.WithEngineServices(context.Background(), &engine.EngineServices{Session: session})
	llm := delayedSummaryLLM()
	model := autoCompactionModel()
	budget, err := compaction.CompactionBudgetForWindow(8192, nil, 2048)
	if err != nil {
		t.Fatalf("budget: %v", err)
	}
	prepareTokens := int(float64(budget.CompactAtTokens) * 0.75)
	compaction.RecordMeasuredRequest("async-compact", compaction.MeasuredRequest{
		PromptTokens:  prepareTokens,
		HistoryLength: 4,
		PrefixKey:     "async-compact",
	})

	started := time.Now()
	prepared := stream.HandleAutoCompaction(ctx, history[:4], model, llm, stream.AutoCompactionOptions{SystemMessage: testStr("sys")})
	if prepared.WasCompacted {
		t.Fatalf("prepare round compacted immediately: %#v", prepared)
	}
	if time.Since(started) > 100*time.Millisecond {
		t.Fatalf("prepare round blocked for %v", time.Since(started))
	}
	if !waitForAsyncStatus(ctx, session, compaction.AsyncCompactionReady) {
		t.Fatalf("async status = %#v, want ready", stream.GetAsyncCompactionStatus(ctx))
	}

	compaction.RecordMeasuredRequest("async-compact", compaction.MeasuredRequest{
		PromptTokens:  budget.CompactAtTokens + 100,
		HistoryLength: len(history),
		PrefixKey:     "async-compact",
	})
	swapped := stream.HandleAutoCompaction(ctx, history, model, llm, stream.AutoCompactionOptions{SystemMessage: testStr("sys")})
	if !swapped.WasCompacted || !swapped.Summarized {
		t.Fatalf("swap = %#v", swapped)
	}
	if len(swapped.ChatHistory) < 3 {
		t.Fatalf("swapped history = %#v", swapped.ChatHistory)
	}
}

func TestCancelAsyncCompactionReturnsToIdle(t *testing.T) {
	history := asyncCompactionHistory()
	session := &testSessionPort{id: "async-cancel", promptCacheKey: "async-cancel", history: history}
	ctx := engine.WithEngineServices(context.Background(), &engine.EngineServices{Session: session})
	stream.CancelAsyncCompaction(ctx)
	if status := stream.GetAsyncCompactionStatus(ctx).Status; status != compaction.AsyncCompactionIdle {
		t.Fatalf("status = %q, want idle", status)
	}
}
