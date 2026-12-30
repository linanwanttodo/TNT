// 本文件：OpenAI 适配器的请求形状测试（通用适配器测试集 + stream_options）。
// 来源：packages/openai-adapters/src/test/openai-adapter.vitest.ts
package test

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func TestOpenAIAdapter(t *testing.T) {
	CreateAdapterTests(t, CreateAdapterTestsOptions{
		ProviderName: "openai",
		Config: openai_adapters.LLMConfig{
			Provider: "openai",
			APIKey:   "test-api-key",
			APIBase:  "https://api.openai.com/v1/",
		},
		ExpectedAPIBase: "https://api.openai.com/v1/",
		CustomHeaders: map[string]string{
			"authorization": "Bearer test-api-key",
			"content-type":  "application/json",
			"accept":        "application/json",
		},
	})
}

func TestOpenAIAdapterStreamUsageDefault(t *testing.T) {
	defaultApi := openai_adapters.ConstructLlmAPI(openai_adapters.LLMConfig{
		Provider: "openai",
		APIKey:   "test-api-key",
	})
	disabledApi := openai_adapters.ConstructLlmAPI(openai_adapters.LLMConfig{
		Provider:      "openai",
		APIKey:        "test-api-key",
		StreamOptions: boolPtr(false),
	})

	body := apis.ChatCompletionCreateParams{
		Model:    "gpt-4",
		Messages: []apis.ChatCompletionMessageParam{{Role: "user", Content: "hello"}},
		Stream:   true,
	}

	defaultOpenAI, ok := defaultApi.(*apis.OpenAIApi)
	if !ok {
		t.Fatalf("默认 api 类型不符：%T", defaultApi)
	}
	modified := defaultOpenAI.ModifyChatBody(body)
	if modified.StreamOptions == nil || !modified.StreamOptions.IncludeUsage {
		t.Fatalf("默认应带 stream_options.include_usage=true")
	}

	disabledOpenAI, ok := disabledApi.(*apis.OpenAIApi)
	if !ok {
		t.Fatalf("禁用 api 类型不符：%T", disabledApi)
	}
	modified = disabledOpenAI.ModifyChatBody(body)
	if modified.StreamOptions != nil {
		t.Fatalf("streamOptions=false 时不应带 stream_options")
	}
}

func boolPtr(v bool) *bool { return &v }
