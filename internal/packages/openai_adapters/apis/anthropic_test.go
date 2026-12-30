// 本文件：Anthropic 适配器的流式推理增量与缓存断点落位测试。
// 来源：packages/openai-adapters/src/apis/Anthropic.test.ts
package apis

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newAnthropicTestResponse(t *testing.T, events []any) *http.Response {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, event := range events {
			encoded, err := json.Marshal(event)
			if err != nil {
				t.Errorf("序列化事件失败：%v", err)
				return
			}
			fmt.Fprintf(w, "data: %s\n\n", encoded)
		}
	}))
	t.Cleanup(server.Close)
	resp, err := http.Get(server.URL)
	if err != nil {
		t.Fatalf("请求本地 SSE 服务失败：%v", err)
	}
	return resp
}

func TestAnthropicStreamThinkingDeltas(t *testing.T) {
	api := NewAnthropicApi(AnthropicConfig{LlmConfig: LlmConfig{Provider: "anthropic", APIKey: "key"}})
	resp := newAnthropicTestResponse(t, []any{
		map[string]any{
			"type":  "content_block_delta",
			"index": 0,
			"delta": map[string]any{"type": "thinking_delta", "thinking": "considering the options"},
		},
		map[string]any{
			"type":  "content_block_delta",
			"index": 0,
			"delta": map[string]any{"type": "text_delta", "text": "the answer"},
		},
	})
	chunks, err := api.handleStreamResponse(context.Background(), resp, "claude-sonnet-4-6").Collect()
	if err != nil {
		t.Fatalf("流解析失败：%v", err)
	}

	var reasoning []ChatCompletionChunk
	for _, chunk := range chunks {
		if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.ReasoningContent != nil {
			reasoning = append(reasoning, chunk)
		}
	}
	if len(reasoning) != 1 {
		t.Fatalf("应恰有 1 个推理增量块，得到 %d", len(reasoning))
	}
	if *reasoning[0].Choices[0].Delta.ReasoningContent != "considering the options" {
		t.Fatalf("推理内容不符：%q", *reasoning[0].Choices[0].Delta.ReasoningContent)
	}
	if reasoning[0].Choices[0].Delta.Content != nil {
		t.Fatal("推理块的 content 应为 nil")
	}
	hasAnswer := false
	for _, chunk := range chunks {
		if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != nil && *chunk.Choices[0].Delta.Content == "the answer" {
			hasAnswer = true
		}
	}
	if !hasAnswer {
		t.Fatal("未找到正文增量 the answer")
	}
}

func anthropicMessageTextHasCacheControl(t *testing.T, message any) bool {
	t.Helper()
	msg, ok := message.(map[string]any)
	if !ok {
		t.Fatalf("消息不是对象：%#v", message)
	}
	content, ok := msg["content"].([]any)
	if !ok {
		return false
	}
	for _, raw := range content {
		part, ok := raw.(map[string]any)
		if !ok || part["type"] != "text" {
			continue
		}
		_, has := part["cache_control"]
		return has
	}
	return false
}

func TestAnthropicConvertBodyAppliesCacheControlToLastTwoUserMessages(t *testing.T) {
	api := NewAnthropicApi(AnthropicConfig{
		LlmConfig:       LlmConfig{Provider: "anthropic", APIKey: "test-key"},
		CachingStrategy: CachingStrategySystemAndTools,
	})
	body, err := api.convertToCleanAnthropicBody(ChatCompletionCreateParams{
		Model: "claude-sonnet-4-20250514",
		Messages: []ChatCompletionMessageParam{
			{Role: "system", Content: "You are helpful."},
			{Role: "user", Content: "First user message"},
			{Role: "assistant", Content: "First response"},
			{Role: "user", Content: "Second user message"},
			{Role: "assistant", Content: "Second response"},
			{Role: "user", Content: "Third user message"},
		},
	})
	if err != nil {
		t.Fatalf("转换失败：%v", err)
	}
	result := CachingStrategies[string(CachingStrategySystemAndTools)](body)
	messages, ok := result["messages"].([]any)
	if !ok {
		t.Fatalf("messages 类型不对：%#v", result["messages"])
	}
	AddCacheControlToLastTwoUserMessages(messages)

	if !anthropicMessageTextHasCacheControl(t, messages[4]) {
		t.Error("最后一条 user 消息应有 cache_control")
	}
	if !anthropicMessageTextHasCacheControl(t, messages[2]) {
		t.Error("倒数第二条 user 消息应有 cache_control")
	}
	if anthropicMessageTextHasCacheControl(t, messages[0]) {
		t.Error("第一条 user 消息不应有 cache_control")
	}
}

func TestAnthropicConvertBodySingleUserMessage(t *testing.T) {
	api := NewAnthropicApi(AnthropicConfig{
		LlmConfig:       LlmConfig{Provider: "anthropic", APIKey: "test-key"},
		CachingStrategy: CachingStrategySystemAndTools,
	})
	body, err := api.convertToCleanAnthropicBody(ChatCompletionCreateParams{
		Model: "claude-sonnet-4-20250514",
		Messages: []ChatCompletionMessageParam{
			{Role: "system", Content: "You are helpful."},
			{Role: "user", Content: "Only user message"},
		},
	})
	if err != nil {
		t.Fatalf("转换失败：%v", err)
	}
	result := CachingStrategies[string(CachingStrategySystemAndTools)](body)
	messages := result["messages"].([]any)
	AddCacheControlToLastTwoUserMessages(messages)
	if !anthropicMessageTextHasCacheControl(t, messages[0]) {
		t.Error("唯一一条 user 消息应有 cache_control")
	}
}

func TestAnthropicConvertBodyNoneStrategyAddsNoCacheControl(t *testing.T) {
	api := NewAnthropicApi(AnthropicConfig{
		LlmConfig:       LlmConfig{Provider: "anthropic", APIKey: "test-key"},
		CachingStrategy: CachingStrategyNone,
	})
	result, err := api.convertBody(ChatCompletionCreateParams{
		Model: "claude-sonnet-4-20250514",
		Messages: []ChatCompletionMessageParam{
			{Role: "user", Content: "Hello"},
			{Role: "assistant", Content: "Hi"},
			{Role: "user", Content: "How are you?"},
		},
	})
	if err != nil {
		t.Fatalf("convertBody 失败：%v", err)
	}
	messages, ok := result["messages"].([]any)
	if !ok {
		t.Fatalf("messages 类型不对：%#v", result["messages"])
	}
	if anthropicMessageTextHasCacheControl(t, messages[2]) {
		t.Error("strategy=none 时不应加 cache_control")
	}
	// 确认序列化后 JSON 中不含 cache_control。
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	if strings.Contains(string(raw), "cache_control") {
		t.Errorf("strategy=none 时请求体不应含 cache_control：%s", raw)
	}
}
