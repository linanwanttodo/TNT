// 本文件：AskSage 适配器的请求形状与未实现方法报错测试。
// 来源：packages/openai-adapters/src/test/asksage-adapter.vitest.ts
package test

import (
	"context"
	"net/http"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func asksageConfig() openai_adapters.LLMConfig {
	return openai_adapters.LLMConfig{
		Provider: "askSage",
		APIKey:   "test-api-key",
		APIBase:  "https://api.asksage.ai/server",
	}
}

func asksageHeaders() map[string]string {
	return map[string]string{
		"Content-Type":    "application/json",
		"accept":          "application/json",
		"x-access-tokens": "test-api-key",
	}
}

func TestAskSageAdapterConstruction(t *testing.T) {
	if api := openai_adapters.ConstructLlmAPI(asksageConfig()); api == nil {
		t.Fatalf("constructLlmApi 返回 nil")
	}
	config := asksageConfig()
	config.Env = map[string]string{
		"email":      "test@example.com",
		"userApiUrl": "https://api.asksage.ai/user",
	}
	if api := openai_adapters.ConstructLlmAPI(config); api == nil {
		t.Fatalf("带 email 配置时 constructLlmApi 返回 nil")
	}
}

func TestAskSageChatCompletionNonStream(t *testing.T) {
	RunAdapterTest(t, AdapterTestCase{
		Config: asksageConfig(),
		Call: func(ctx context.Context, api apis.BaseLlmApi) error {
			_, err := api.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
				Model:    "gpt-4o",
				Messages: []apis.ChatCompletionMessageParam{{Role: "user", Content: "hello"}},
			})
			return err
		},
		ExpectedRequest: ExpectedRequest{
			Path:    "/server/query",
			Method:  http.MethodPost,
			Headers: asksageHeaders(),
			Body: map[string]any{
				"message":          "hello",
				"model":            "gpt-4o",
				"temperature":      0,
				"mode":             "chat",
				"limit_references": 0,
			},
		},
		MockResponse: map[string]any{"text": "Hello! How can I help you today?", "status": 200},
	})
}

func TestAskSageChatCompletionWithSystemMessage(t *testing.T) {
	RunAdapterTest(t, AdapterTestCase{
		Config: asksageConfig(),
		Call: func(ctx context.Context, api apis.BaseLlmApi) error {
			_, err := api.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
				Model: "gpt-4o",
				Messages: []apis.ChatCompletionMessageParam{
					{Role: "system", Content: "You are a helpful assistant."},
					{Role: "user", Content: "hello"},
				},
			})
			return err
		},
		ExpectedRequest: ExpectedRequest{
			Path:    "/server/query",
			Method:  http.MethodPost,
			Headers: asksageHeaders(),
			Body: map[string]any{
				"message":          []any{map[string]any{"user": "me", "message": "hello"}},
				"model":            "gpt-4o",
				"temperature":      0,
				"mode":             "chat",
				"limit_references": 0,
				"system_prompt":    "You are a helpful assistant.",
			},
		},
		MockResponse: map[string]any{"text": "Hello! I'm here to help.", "status": 200},
	})
}

func TestAskSageChatCompletionMultiTurn(t *testing.T) {
	RunAdapterTest(t, AdapterTestCase{
		Config: asksageConfig(),
		Call: func(ctx context.Context, api apis.BaseLlmApi) error {
			_, err := api.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
				Model: "gpt-4o",
				Messages: []apis.ChatCompletionMessageParam{
					{Role: "user", Content: "What is 2+2?"},
					{Role: "assistant", Content: "4"},
					{Role: "user", Content: "And 3+3?"},
				},
			})
			return err
		},
		ExpectedRequest: ExpectedRequest{
			Path:    "/server/query",
			Method:  http.MethodPost,
			Headers: asksageHeaders(),
			Body: map[string]any{
				"message": []any{
					map[string]any{"user": "me", "message": "What is 2+2?"},
					map[string]any{"user": "gpt", "message": "4"},
					map[string]any{"user": "me", "message": "And 3+3?"},
				},
				"model":            "gpt-4o",
				"temperature":      0,
				"mode":             "chat",
				"limit_references": 0,
			},
		},
		MockResponse: map[string]any{"text": "6", "status": 200},
	})
}

func TestAskSageChatCompletionWithTools(t *testing.T) {
	tools := []apis.ChatCompletionTool{{
		Type: "function",
		Function: apis.ChatCompletionFunction{
			Name:        "get_weather",
			Description: "Get current weather for a location",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"location": map[string]any{"type": "string", "description": "City name"},
				},
				"required": []any{"location"},
			},
		},
	}}
	RunAdapterTest(t, AdapterTestCase{
		Config: asksageConfig(),
		Call: func(ctx context.Context, api apis.BaseLlmApi) error {
			_, err := api.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
				Model:      "gpt-4o",
				Messages:   []apis.ChatCompletionMessageParam{{Role: "user", Content: "What's the weather in NYC?"}},
				Tools:      tools,
				ToolChoice: "auto",
			})
			return err
		},
		ExpectedRequest: ExpectedRequest{
			Path:    "/server/query",
			Method:  http.MethodPost,
			Headers: asksageHeaders(),
			Body: map[string]any{
				"message":          "What's the weather in NYC?",
				"model":            "gpt-4o",
				"temperature":      0,
				"mode":             "chat",
				"limit_references": 0,
				"tools":            []any{tools[0]},
				"tool_choice":      "auto",
			},
		},
		MockResponse: map[string]any{
			"tool_calls": []any{map[string]any{
				"id": "call_123", "type": "function",
				"function": map[string]any{"name": "get_weather", "arguments": `{"location":"NYC"}`},
			}},
			"status": 200,
		},
	})
}

func TestAskSageChatCompletionStreamConvertsJSON(t *testing.T) {
	RunAdapterTest(t, AdapterTestCase{
		Config: asksageConfig(),
		Call: func(ctx context.Context, api apis.BaseLlmApi) error {
			stream := api.ChatCompletionStream(ctx, apis.ChatCompletionCreateParams{
				Model:    "gpt-4o",
				Messages: []apis.ChatCompletionMessageParam{{Role: "user", Content: "hello"}},
				Stream:   true,
			})
			for range stream.Ch {
			}
			return stream.ReadErr()
		},
		ExpectedRequest: ExpectedRequest{
			Path:    "/server/query",
			Method:  http.MethodPost,
			Headers: asksageHeaders(),
			Body: map[string]any{
				"message":          "hello",
				"model":            "gpt-4o",
				"temperature":      0,
				"mode":             "chat",
				"limit_references": 0,
			},
		},
		MockResponse: map[string]any{"text": "Hello! How can I help you today?", "status": 200},
	})
}

func TestAskSageUnsupportedMethods(t *testing.T) {
	api := openai_adapters.ConstructLlmAPI(asksageConfig())
	ctx := context.Background()

	if _, err := api.Embed(ctx, apis.EmbeddingCreateParams{Model: "text-embedding-ada-002", Input: []string{"Hello"}}); err == nil || err.Error() != "AskSage does not support embeddings" {
		t.Fatalf("Embed 错误 = %v", err)
	}
	if _, err := api.Rerank(ctx, apis.RerankCreateParams{Model: "rerank-model", Query: "q", Documents: []string{"d1"}}); err == nil || err.Error() != "AskSage does not support reranking" {
		t.Fatalf("Rerank 错误 = %v", err)
	}
	if _, err := api.CompletionNonStream(ctx, apis.CompletionCreateParams{Model: "gpt-4o", Prompt: "Hello"}); err == nil || err.Error() != "AskSage does not support legacy completions API" {
		t.Fatalf("CompletionNonStream 错误 = %v", err)
	}
	models, err := api.List(ctx)
	if err != nil {
		t.Fatalf("List 失败：%v", err)
	}
	if len(models) != 0 {
		t.Fatalf("List 应返回空数组，得到 %#v", models)
	}
}
