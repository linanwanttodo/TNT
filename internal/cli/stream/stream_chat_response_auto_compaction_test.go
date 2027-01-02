// 自动压缩测试：舒适窗口不动历史、强制压缩摘要、中断与错误时保留历史。
//
// 来源：extensions/cli/src/stream/streamChatResponse.autoCompaction.test.ts
package stream_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func autoCompactionModel() schemas.ModelConfig {
	return schemas.ModelConfig{
		Provider: "openai",
		Name:     "gpt-4",
		Model:    "gpt-4",
		DefaultCompletionOptions: &schemas.CompletionOptions{
			ContextLength: float64Ptr(8192),
			MaxTokens:     float64Ptr(2048),
		},
	}
}

func autoCompactionHistory() []core.ChatHistoryItem {
	return []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "system", Content: "You are a helpful assistant."}},
		{Message: core.ChatMessage{Role: "user", Content: "Hello " + strings.Repeat("history details ", 100)}},
		{Message: core.ChatMessage{Role: "assistant", Content: "Hi there! " + strings.Repeat("history details ", 100)}},
	}
}

func autoCompactionContext(history []core.ChatHistoryItem, id string) context.Context {
	session := &testSessionPort{id: id, history: history}
	return engine.WithEngineServices(context.Background(), &engine.EngineServices{Session: session})
}

func TestHandleAutoCompactionReturnsOriginalWhenNotNeeded(t *testing.T) {
	history := autoCompactionHistory()
	ctx := autoCompactionContext(history, "test-session")
	result := stream.HandleAutoCompaction(ctx, history, autoCompactionModel(), &testLlmApi{}, stream.AutoCompactionOptions{})
	if result.WasCompacted || result.Summarized || result.CompactionIndex != nil {
		t.Fatalf("result = %#v", result)
	}
	if len(result.ChatHistory) != len(history) {
		t.Fatalf("history changed")
	}
}

func TestHandleAutoCompactionCompactsWhenForced(t *testing.T) {
	history := autoCompactionHistory()
	ctx := autoCompactionContext(history, "forced-session")
	llm := summaryStreamLLM()
	var messages []string
	result := stream.HandleAutoCompaction(ctx, history, autoCompactionModel(), llm, stream.AutoCompactionOptions{
		Force: true,
		Callbacks: &stream.AutoCompactionCallbacks{OnSystemMessage: func(message string) {
			messages = append(messages, message)
		}},
	})
	if !result.WasCompacted || !result.Summarized {
		t.Fatalf("result = %#v", result)
	}
	if llm.requestCount() == 0 {
		t.Fatal("summarizer was not called")
	}
	if result.CompactionIndex == nil {
		t.Fatal("compaction index missing")
	}
	_ = messages
}

func TestHandleAutoCompactionSkipsWhenInterrupted(t *testing.T) {
	history := autoCompactionHistory()
	ctx := autoCompactionContext(history, "interrupted-session")
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	result := stream.HandleAutoCompaction(ctx, history, autoCompactionModel(), summaryStreamLLM(), stream.AutoCompactionOptions{
		Force: true,
		Abort: cancelCtx,
	})
	if result.WasCompacted || len(result.ChatHistory) != len(history) {
		t.Fatalf("result = %#v", result)
	}
}

func TestHandleAutoCompactionHandlesMissingModel(t *testing.T) {
	history := autoCompactionHistory()
	result := stream.HandleAutoCompaction(context.Background(), history, schemas.ModelConfig{}, &testLlmApi{}, stream.AutoCompactionOptions{Force: true})
	if result.WasCompacted || len(result.ChatHistory) != len(history) {
		t.Fatalf("result = %#v", result)
	}
}

func TestHandleAutoCompactionHandlesErrors(t *testing.T) {
	history := autoCompactionHistory()
	ctx := autoCompactionContext(history, "error-session")
	llm := &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		return testStreamError(errors.New("Compaction failed"))
	}}
	result := stream.HandleAutoCompaction(ctx, history, autoCompactionModel(), llm, stream.AutoCompactionOptions{Force: true})
	if result.WasCompacted || len(result.ChatHistory) != len(history) {
		t.Fatalf("result = %#v", result)
	}
}
