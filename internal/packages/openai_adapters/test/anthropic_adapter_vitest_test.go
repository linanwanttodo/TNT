// 本文件：Anthropic 适配器的请求形状与未实现方法测试。
// 来源：packages/openai-adapters/src/test/anthropic-adapter.vitest.ts
package test

import (
	"context"
	"net/http"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func anthropicConfig() openai_adapters.LLMConfig {
	return openai_adapters.LLMConfig{
		Provider: "anthropic",
		APIKey:   "test-api-key",
		APIBase:  "https://api.anthropic.com/v1/",
	}
}

func anthropicHeaders() map[string]string {
	return map[string]string{
		"Content-Type":      "application/json",
		"Accept":            "application/json",
		"anthropic-version": "2023-06-01",
		"x-api-key":         "test-api-key",
	}
}

func anthropicUserBlock() map[string]any {
	return map[string]any{
		"cache_control": map[string]any{"type": "ephemeral", "ttl": "1h"},
		"type":          "text",
		"text":          "hello",
	}
}

func TestAnthropicAdapterConstruction(t *testing.T) {
	if api := openai_adapters.ConstructLlmAPI(anthropicConfig()); api == nil {
		t.Fatalf("constructLlmApi 返回 nil")
	}
}

func TestAnthropicChatCompletionNonStream(t *testing.T) {
	RunAdapterTest(t, AdapterTestCase{
		Config: anthropicConfig(),
		Call: func(ctx context.Context, api apis.BaseLlmApi) error {
			_, err := api.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
				Model:    "claude-sonnet-4-5",
				Messages: []apis.ChatCompletionMessageParam{{Role: "user", Content: "hello"}},
			})
			return err
		},
		ExpectedRequest: ExpectedRequest{
			Path:    "/v1/messages",
			Method:  http.MethodPost,
			Headers: anthropicHeaders(),
			Body: map[string]any{
				"messages": []any{map[string]any{
					"role":    "user",
					"content": []any{anthropicUserBlock()},
				}},
				"model":      "claude-sonnet-4-5",
				"max_tokens": 32000,
			},
		},
		MockResponse: map[string]any{
			"id": "msg_test", "type": "message", "role": "assistant",
			"content":       []any{map[string]any{"type": "text", "text": "Hello! How can I help you today?"}},
			"model":         "claude-sonnet-4-5",
			"stop_reason":   "end_turn",
			"stop_sequence": nil,
			"usage":         map[string]any{"input_tokens": 10, "output_tokens": 15},
		},
	})
}

func TestAnthropicChatCompletionStream(t *testing.T) {
	RunAdapterTest(t, AdapterTestCase{
		Config: anthropicConfig(),
		Call: func(ctx context.Context, api apis.BaseLlmApi) error {
			stream := api.ChatCompletionStream(ctx, apis.ChatCompletionCreateParams{
				Model:    "claude-sonnet-4-5",
				Messages: []apis.ChatCompletionMessageParam{{Role: "user", Content: "hello"}},
				Stream:   true,
			})
			for range stream.Ch {
			}
			return stream.ReadErr()
		},
		ExpectedRequest: ExpectedRequest{
			Path:    "/v1/messages",
			Method:  http.MethodPost,
			Headers: anthropicHeaders(),
			Body: map[string]any{
				"messages": []any{map[string]any{
					"role":    "user",
					"content": []any{anthropicUserBlock()},
				}},
				"model":      "claude-sonnet-4-5",
				"max_tokens": 32000,
				"stream":     true,
			},
		},
		MockStream: []any{
			map[string]any{
				"type":  "content_block_delta",
				"delta": map[string]any{"type": "text_delta", "text": "Hello"},
			},
			map[string]any{
				"type":  "content_block_delta",
				"delta": map[string]any{"type": "text_delta", "text": " world"},
			},
		},
	})
}

func TestAnthropicChatCompletionStreamWithSystemMessage(t *testing.T) {
	RunAdapterTest(t, AdapterTestCase{
		Config: anthropicConfig(),
		Call: func(ctx context.Context, api apis.BaseLlmApi) error {
			stream := api.ChatCompletionStream(ctx, apis.ChatCompletionCreateParams{
				Model: "claude-sonnet-4-5",
				Messages: []apis.ChatCompletionMessageParam{
					{Role: "system", Content: "You are a helpful assistant."},
					{Role: "user", Content: "hello"},
				},
				Stream: true,
			})
			for range stream.Ch {
			}
			return stream.ReadErr()
		},
		ExpectedRequest: ExpectedRequest{
			Path:    "/v1/messages",
			Method:  http.MethodPost,
			Headers: anthropicHeaders(),
			Body: map[string]any{
				"messages": []any{map[string]any{
					"role":    "user",
					"content": []any{anthropicUserBlock()},
				}},
				"system": []any{map[string]any{
					"type":          "text",
					"text":          "You are a helpful assistant.",
					"cache_control": map[string]any{"type": "ephemeral", "ttl": "1h"},
				}},
				"model":      "claude-sonnet-4-5",
				"max_tokens": 32000,
				"stream":     true,
			},
		},
		MockStream: []any{
			map[string]any{
				"type":  "content_block_delta",
				"delta": map[string]any{"type": "text_delta", "text": "Hello"},
			},
		},
	})
}

func TestAnthropicEmbedNotImplemented(t *testing.T) {
	api := openai_adapters.ConstructLlmAPI(anthropicConfig())
	_, err := api.Embed(context.Background(), apis.EmbeddingCreateParams{
		Model: "text-embedding-ada-002",
		Input: []string{"Hello", "World"},
	})
	if err == nil || err.Error() != "Method not implemented." {
		t.Fatalf("Embed 错误 = %v，期望 Method not implemented.", err)
	}
}
