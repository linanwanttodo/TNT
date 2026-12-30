// 强制压缩绕过熔断测试：熔断后仅允许一次强制尝试，再强制被拒绝。
//
// 来源：extensions/cli/src/stream/streamChatResponse.forceCompaction.test.ts
package stream_test

import (
	"context"
	"errors"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

type failingLlmApi struct {
	*testLlmApi
	calls int
}

func (a *failingLlmApi) ChatCompletionStream(ctx context.Context, body apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
	a.calls++
	return testStreamError(errors.New("summary refused"))
}

func testStreamError(err error) apis.Stream[apis.ChatCompletionChunk] {
	ch := make(chan apis.ChatCompletionChunk)
	close(ch)
	errCh := make(chan error, 1)
	errCh <- err
	return apis.Stream[apis.ChatCompletionChunk]{Ch: ch, Err: errCh}
}

func TestForcedCompactionAllowsOneAttemptPastBreaker(t *testing.T) {
	model := schemas.ModelConfig{
		Provider: "openai",
		Name:     "gpt-4",
		Model:    "gpt-4",
		DefaultCompletionOptions: &schemas.CompletionOptions{
			ContextLength: float64Ptr(200_000),
			MaxTokens:     float64Ptr(4096),
		},
	}
	history := []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "user", Content: "Hello"}},
		{Message: core.ChatMessage{Role: "assistant", Content: "Hi there!"}},
	}
	llm := &failingLlmApi{testLlmApi: &testLlmApi{}}
	session := &testSessionPort{id: "force-session"}
	ctx := engine.WithEngineServices(context.Background(), &engine.EngineServices{Session: session})
	options := stream.AutoCompactionOptions{Force: true, SystemMessage: testStr("System message")}
	for i := 0; i < 3; i++ {
		stream.HandleAutoCompaction(ctx, history, model, llm, options)
	}
	if llm.calls != 3 {
		t.Fatalf("summary calls after 3 failures = %d, want 3", llm.calls)
	}
	stream.HandleAutoCompaction(ctx, history, model, llm, stream.AutoCompactionOptions{SystemMessage: testStr("System message")})
	if llm.calls != 3 {
		t.Fatalf("ordinary call used breaker: calls = %d, want 3", llm.calls)
	}
	stream.HandleAutoCompaction(ctx, history, model, llm, options)
	if llm.calls != 4 {
		t.Fatalf("forced bypass attempts = %d, want 4", llm.calls)
	}
	stream.HandleAutoCompaction(ctx, history, model, llm, options)
	if llm.calls != 4 {
		t.Fatalf("second forced bypass allowed: calls = %d, want 4", llm.calls)
	}
}
