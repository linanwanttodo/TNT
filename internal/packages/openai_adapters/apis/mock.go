// 本文件：Mock 适配器（本地模拟响应，用于测试与离线演示）。
// 来源：packages/openai-adapters/src/apis/Mock.ts
package apis

import (
	"context"
	"strings"
	"time"
)

const mockResponse = "This is a mock response from the OpenAI API. It can be returned all at once or streamed chunk by chunk."

// MockApi 实现 BaseLlmApi 的本地模拟。
type MockApi struct {
	// Delay 是每次响应的模拟延迟；测试可置 0。streamDelay 为每块延迟。
	Delay       time.Duration
	StreamDelay time.Duration
}

// NewMockApi 构造 Mock 适配器（默认延迟与 TS 一致：800ms / 每块 100ms）。
func NewMockApi() *MockApi {
	return &MockApi{Delay: 800 * time.Millisecond, StreamDelay: 100 * time.Millisecond}
}

func mockContent(messages []ChatCompletionMessageParam) string {
	content := lastMessageContent(messages)
	if content == nil || *content == "" {
		return mockResponse
	}
	return *content
}

func sleepCtx(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

// ChatCompletionNonStream 延迟后回显最后一条消息（或默认文案）。
func (a *MockApi) ChatCompletionNonStream(ctx context.Context, body ChatCompletionCreateParams) (*ChatCompletion, error) {
	sleepCtx(ctx, a.Delay)
	content := mockContent(body.Messages)
	return ChatCompletionResult(ChatCompletionResultOptions{Content: &content, Model: body.Model}), nil
}

// ChatCompletionStream 按空格分块流式回显。
func (a *MockApi) ChatCompletionStream(ctx context.Context, body ChatCompletionCreateParams) Stream[ChatCompletionChunk] {
	content := mockContent(body.Messages)
	return a.streamContent(ctx, body.Model, content)
}

func (a *MockApi) streamContent(ctx context.Context, model, content string) Stream[ChatCompletionChunk] {
	ch := make(chan ChatCompletionChunk)
	errCh := make(chan error, 1)
	go func() {
		defer close(ch)
		defer func() { errCh <- nil }()
		words := strings.Split(content, " ")
		for _, word := range words {
			sleepCtx(ctx, a.StreamDelay)
			piece := word + " "
			chunk := ChatChunk(ChatChunkOptions{Content: &piece, Model: model})
			select {
			case ch <- chunk:
			case <-ctx.Done():
				return
			}
		}
	}()
	return Stream[ChatCompletionChunk]{Ch: ch, Err: errCh}
}

// CompletionNonStream 延迟后回显 prompt。
func (a *MockApi) CompletionNonStream(ctx context.Context, body CompletionCreateParams) (*Completion, error) {
	sleepCtx(ctx, a.Delay)
	prompt, _ := body.Prompt.(string)
	finish := "stop"
	return &Completion{
		ID:      "mock-completion",
		Object:  "text_completion",
		Created: nowMillis(),
		Model:   body.Model,
		Choices: []CompletionChoice{{Text: prompt, Index: 0, FinishReason: &finish}},
	}, nil
}

// CompletionStream 按空格分块流式回显 prompt。
func (a *MockApi) CompletionStream(ctx context.Context, body CompletionCreateParams) Stream[Completion] {
	ch := make(chan Completion)
	errCh := make(chan error, 1)
	prompt, _ := body.Prompt.(string)
	go func() {
		defer close(ch)
		defer func() { errCh <- nil }()
		for _, word := range strings.Split(prompt, " ") {
			sleepCtx(ctx, a.StreamDelay)
			finish := "stop"
			item := Completion{
				ID:      "mock-chunk",
				Object:  "text_completion",
				Created: nowMillis(),
				Model:   body.Model,
				Choices: []CompletionChoice{{Text: word + " ", Index: 0, FinishReason: &finish}},
			}
			select {
			case ch <- item:
			case <-ctx.Done():
				return
			}
		}
	}()
	return Stream[Completion]{Ch: ch, Err: errCh}
}

// FimStream 按空格分块流式回显 prompt。
func (a *MockApi) FimStream(ctx context.Context, body FimCreateParamsStreaming) Stream[ChatCompletionChunk] {
	prompt, _ := body.Prompt.(string)
	return a.streamContent(ctx, body.Model, prompt)
}

// Embed 返回 1536 维零向量。
func (a *MockApi) Embed(ctx context.Context, body EmbeddingCreateParams) (*CreateEmbeddingResponse, error) {
	sleepCtx(ctx, 400*time.Millisecond)
	return &CreateEmbeddingResponse{
		Object: "list",
		Model:  body.Model,
		Data:   []EmbeddingItem{{Index: 0, Embedding: make([]float64, 1536), Object: "embedding"}},
		Usage:  EmbeddingUsage{PromptTokens: 0, TotalTokens: 0},
	}, nil
}

// Rerank 未实现。
func (a *MockApi) Rerank(ctx context.Context, body RerankCreateParams) (*CreateRerankResponse, error) {
	return nil, errNotImplemented
}

// List 返回单个 mock-model。
func (a *MockApi) List(ctx context.Context) ([]Model, error) {
	model := ModelEntry("mock-model", "mock")
	return []Model{model}, nil
}
