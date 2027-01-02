// PreCompact hook 测试：摘要前触发，拒绝时不压缩，不摘要时不触发。
//
// 来源：extensions/cli/src/stream/streamChatResponse.preCompact.test.ts
package stream_test

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func preCompactModel() schemas.ModelConfig {
	return schemas.ModelConfig{
		Provider: "openai",
		Name:     "gpt-4",
		Model:    "gpt-4",
		DefaultCompletionOptions: &schemas.CompletionOptions{
			ContextLength: float64Ptr(200_000),
			MaxTokens:     float64Ptr(4096),
		},
	}
}

func preCompactHistory() []core.ChatHistoryItem {
	return []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "system", Content: "You are a helpful assistant."}},
		{Message: core.ChatMessage{Role: "user", Content: "Hello " + strings.Repeat("history details ", 100)}},
		{Message: core.ChatMessage{Role: "assistant", Content: "Hi there! " + strings.Repeat("history details ", 100)}},
	}
}

func summaryStreamLLM() *testLlmApi {
	return &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		return testStreamOf(testContentChunk(validCompactionSummary))
	}}
}

func TestPreCompactHookFiresBeforeSummarization(t *testing.T) {
	prev := stream.FirePreCompactHook
	t.Cleanup(func() { stream.FirePreCompactHook = prev })
	var triggers []string
	stream.FirePreCompactHook = func(context.Context, string, any) engine.HookEventResult {
		triggers = append(triggers, "preCompact:auto")
		return engine.HookEventResult{}
	}
	history := preCompactHistory()
	session := &testSessionPort{id: "pre-compact-session", history: history}
	ctx := engine.WithEngineServices(context.Background(), &engine.EngineServices{Session: session})
	result := stream.HandleAutoCompaction(ctx, history, preCompactModel(), summaryStreamLLM(), stream.AutoCompactionOptions{Force: true})
	if len(triggers) != 1 || triggers[0] != "preCompact:auto" {
		t.Fatalf("triggers = %#v", triggers)
	}
	if !result.WasCompacted {
		t.Fatalf("result = %#v", result)
	}
}

func TestPreCompactHookRefusalSkipsSummarization(t *testing.T) {
	prev := stream.FirePreCompactHook
	t.Cleanup(func() { stream.FirePreCompactHook = prev })
	var triggers []string
	stream.FirePreCompactHook = func(context.Context, string, any) engine.HookEventResult {
		triggers = append(triggers, "preCompact:auto")
		return engine.HookEventResult{Blocked: true, BlockReason: "keep the full transcript"}
	}
	history := preCompactHistory()
	llm := summaryStreamLLM()
	session := &testSessionPort{id: "pre-compact-session", history: history}
	ctx := engine.WithEngineServices(context.Background(), &engine.EngineServices{Session: session})
	result := stream.HandleAutoCompaction(ctx, history, preCompactModel(), llm, stream.AutoCompactionOptions{Force: true})
	if len(triggers) != 1 {
		t.Fatalf("triggers = %#v", triggers)
	}
	if result.WasCompacted || len(result.ChatHistory) != len(history) {
		t.Fatalf("result = %#v", result)
	}
	if llm.requestCount() != 0 {
		t.Fatalf("llm calls = %d, want 0", llm.requestCount())
	}
}

func TestPreCompactHookNotFiredWhenNoSummaryNeeded(t *testing.T) {
	prev := stream.FirePreCompactHook
	t.Cleanup(func() { stream.FirePreCompactHook = prev })
	triggers := 0
	stream.FirePreCompactHook = func(context.Context, string, any) engine.HookEventResult {
		triggers++
		return engine.HookEventResult{}
	}
	session := &testSessionPort{id: "pre-compact-session", history: preCompactHistory()}
	ctx := engine.WithEngineServices(context.Background(), &engine.EngineServices{Session: session})
	result := stream.HandleAutoCompaction(ctx, preCompactHistory(), preCompactModel(), summaryStreamLLM(), stream.AutoCompactionOptions{})
	if triggers != 0 || result.WasCompacted {
		t.Fatalf("triggers = %d, result = %#v", triggers, result)
	}
}
