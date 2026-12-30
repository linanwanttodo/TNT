// system message 校验测试：调用方提供系统提示词时不再查询服务，容量检查含安全缓冲。
//
// 来源：extensions/cli/src/stream/streamChatResponse.systemMessage.test.ts
package stream_test

import (
	"context"
	"strings"
	"testing"

	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func systemMessageTestModel() schemas.ModelConfig {
	return schemas.ModelConfig{
		Model:    "test-model",
		Provider: "openai",
		DefaultCompletionOptions: &schemas.CompletionOptions{
			ContextLength: float64Ptr(1000),
			MaxTokens:     float64Ptr(100),
		},
	}
}

func TestProcessStreamingResponseUsesProvidedSystemMessageWithoutService(t *testing.T) {
	llm := &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		return testStreamOf(testContentChunk("test"))
	}}
	_, err := stream.ProcessStreamingResponse(context.Background(), stream.ProcessStreamingResponseOptions{
		ChatHistory:   testUserHistory("test"),
		Model:         systemMessageTestModel(),
		LlmAPI:        llm,
		SystemMessage: "System instructions",
	})
	if err != nil {
		t.Fatalf("process failed: %v", err)
	}
	if llm.requestCount() != 1 {
		t.Fatalf("requests = %d, want 1", llm.requestCount())
	}
}

func TestProcessStreamingResponseAcceptsSystemMessageWhenHistoryFits(t *testing.T) {
	llm := &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		return testStreamOf(testContentChunk("test"))
	}}
	result, err := stream.ProcessStreamingResponse(context.Background(), stream.ProcessStreamingResponseOptions{
		ChatHistory:   testUserHistory(strings.Repeat("x", 800)),
		Model:         systemMessageTestModel(),
		LlmAPI:        llm,
		SystemMessage: strings.Repeat("x", 200),
	})
	if err != nil {
		t.Fatalf("process failed: %v", err)
	}
	if result.Content != "test" {
		t.Fatalf("content = %q", result.Content)
	}
}

func TestProcessStreamingResponseRejectsSystemMessageOverSafetyBuffer(t *testing.T) {
	llm := &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		return testStreamOf(testContentChunk("test"))
	}}
	_, err := stream.ProcessStreamingResponse(context.Background(), stream.ProcessStreamingResponseOptions{
		ChatHistory:   testUserHistory(strings.Repeat("x", 3600)),
		Model:         systemMessageTestModel(),
		LlmAPI:        llm,
		SystemMessage: strings.Repeat("x", 800),
	})
	if err == nil {
		t.Fatal("expected validation error")
	}
}
