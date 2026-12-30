// 提示词缓存键测试：普通会话与委派运行复用同一个 parent key。
//
// 来源：extensions/cli/src/stream/streamChatResponse.promptCache.test.ts
package stream_test

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func runPromptCacheRequest(t *testing.T, session *testSessionPort) apis.ChatCompletionCreateParams {
	t.Helper()
	llm := &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		return testStreamOf(testContentChunk("ok"))
	}}
	ctx := engine.WithEngineServices(context.Background(), &engine.EngineServices{Session: session})
	_, err := stream.ProcessStreamingResponse(ctx, stream.ProcessStreamingResponseOptions{
		ChatHistory:   testUserHistory("Test prompt"),
		Model:         testModel("test-model"),
		LlmAPI:        llm,
		SystemMessage: "",
	})
	if err != nil {
		t.Fatalf("process failed: %v", err)
	}
	return llm.requestAt(0)
}

func TestProcessStreamingResponseSendsConversationPromptCacheKey(t *testing.T) {
	request := runPromptCacheRequest(t, &testSessionPort{id: "session-a", promptCacheKey: "tnt-session-a"})
	if request.PromptCacheKey == nil || *request.PromptCacheKey != "tnt-session-a" {
		t.Fatalf("prompt_cache_key = %v", request.PromptCacheKey)
	}
}

func TestProcessStreamingResponseReusesParentKeyForDelegatedRun(t *testing.T) {
	request := runPromptCacheRequest(t, &testSessionPort{
		id:             "session-a:1",
		conversationID: "session-a",
		promptCacheKey: "tnt-session-a",
	})
	if request.PromptCacheKey == nil || *request.PromptCacheKey != "tnt-session-a" {
		t.Fatalf("prompt_cache_key = %v", request.PromptCacheKey)
	}
}
