// 本文件：Bedrock 流末尾 metadata 事件的用量转换测试。
// 来源：packages/openai-adapters/src/apis/Bedrock.test.ts
package apis

import (
	"context"
	"strings"
	"testing"
)

func bedrockTestEvents() []map[string]any {
	return []map[string]any{
		{"contentBlockDelta": map[string]any{"delta": map[string]any{"text": "hel"}}},
		{"contentBlockDelta": map[string]any{"delta": map[string]any{"text": "lo"}}},
		{"metadata": map[string]any{"usage": map[string]any{
			"inputTokens": float64(21), "outputTokens": float64(7), "totalTokens": float64(28),
		}}},
	}
}

func newTestBedrockApi(t *testing.T, events []map[string]any) *BedrockApi {
	t.Helper()
	api, err := NewBedrockApi(LlmConfig{Provider: "bedrock"})
	if err != nil {
		t.Fatalf("构造 BedrockApi 失败：%v", err)
	}
	api.EventSource = func(ctx context.Context, requestBody map[string]any) (<-chan map[string]any, <-chan error, error) {
		ch := make(chan map[string]any)
		errCh := make(chan error, 1)
		go func() {
			defer close(ch)
			for _, event := range events {
				ch <- event
			}
			errCh <- nil
		}()
		return ch, errCh, nil
	}
	return api
}

func TestBedrockStreamMetadataBecomesUsageChunk(t *testing.T) {
	api := newTestBedrockApi(t, bedrockTestEvents())
	body := ChatCompletionCreateParams{
		Model:    "anthropic.claude-3-haiku",
		Messages: []ChatCompletionMessageParam{{Role: "user", Content: "hi"}},
	}
	chunks, err := api.ChatCompletionStream(context.Background(), body).Collect()
	if err != nil {
		t.Fatalf("流式补全失败：%v", err)
	}

	var content strings.Builder
	for _, chunk := range chunks {
		if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != nil {
			content.WriteString(*chunk.Choices[0].Delta.Content)
		}
	}
	if content.String() != "hello" {
		t.Fatalf("拼出的内容应为 hello，得到 %q", content.String())
	}
	last := chunks[len(chunks)-1]
	if last.Usage == nil {
		t.Fatalf("最后一块应带 usage：%#v", last)
	}
	if last.Usage.PromptTokens != 21 || last.Usage.CompletionTokens != 7 || last.Usage.TotalTokens != 28 {
		t.Fatalf("usage 应为 21/7/28，得到 %d/%d/%d",
			last.Usage.PromptTokens, last.Usage.CompletionTokens, last.Usage.TotalTokens)
	}
}

func TestBedrockNonStreamCarriesUsage(t *testing.T) {
	api := newTestBedrockApi(t, bedrockTestEvents())
	body := ChatCompletionCreateParams{
		Model:    "anthropic.claude-3-haiku",
		Messages: []ChatCompletionMessageParam{{Role: "user", Content: "hi"}},
	}
	response, err := api.ChatCompletionNonStream(context.Background(), body)
	if err != nil {
		t.Fatalf("非流式补全失败：%v", err)
	}
	if response.Choices[0].Message.Content == nil || *response.Choices[0].Message.Content != "hello" {
		t.Fatalf("内容应为 hello，得到 %#v", response.Choices[0].Message.Content)
	}
	if response.Usage == nil {
		t.Fatal("非流式响应应带 usage")
	}
	if response.Usage.PromptTokens != 21 || response.Usage.CompletionTokens != 7 || response.Usage.TotalTokens != 28 {
		t.Fatalf("usage 应为 21/7/28，得到 %d/%d/%d",
			response.Usage.PromptTokens, response.Usage.CompletionTokens, response.Usage.TotalTokens)
	}
}

func TestBedrockSupportsCachePointsAndTTL(t *testing.T) {
	if !supportsCachePoints("anthropic.claude-sonnet-4-5-20250929-v1:0") {
		t.Error("Claude 模型应支持 cachePoint")
	}
	if !supportsCachePoints("amazon.nova-pro-v1:0") {
		t.Error("Nova 模型应支持 cachePoint")
	}
	if supportsCachePoints("meta.llama4-maverick-17b-instruct-v1:0") {
		t.Error("Llama 模型不应支持 cachePoint")
	}
	cases := []struct {
		model string
		want  bool
	}{
		{"anthropic.claude-sonnet-4-5-20250929-v1:0", true},
		{"anthropic.claude-opus-4-6-v1", true},
		{"anthropic.claude-3-5-sonnet-latest", false},
		{"amazon.nova-pro-v1:0", false},
	}
	for _, tc := range cases {
		if got := supportsExtendedTTL(tc.model); got != tc.want {
			t.Errorf("supportsExtendedTTL(%q) = %v，期望 %v", tc.model, got, tc.want)
		}
	}
}
