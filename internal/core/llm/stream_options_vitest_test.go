// 文件用途：streamOptions 模型配置测试（禁用时不带 stream_options，缺省时带 include_usage=true）。
// 来源：core/llm/streamOptions.vitest.ts
package llm

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func TestStreamOptionsModelConfiguration(t *testing.T) {
	const testAPIKey = "test-key"

	buildBody := func(api apis.BaseLlmApi) apis.ChatCompletionCreateParams {
		openAI, ok := api.(*apis.OpenAIApi)
		if !ok {
			t.Fatalf("expected *apis.OpenAIApi, got %T", api)
		}
		return openAI.ModifyChatBody(apis.ChatCompletionCreateParams{
			Model:    "gpt-4",
			Messages: []apis.ChatCompletionMessageParam{{Role: "user", Content: "hello"}},
			Stream:   true,
		})
	}

	t.Run("omits stream_options when disabled in the parsed model configuration", func(t *testing.T) {
		disabled := false
		api := openai_adapters.ConstructLlmAPI(openai_adapters.LLMConfig{
			Provider:      "openai",
			APIKey:        testAPIKey,
			StreamOptions: &disabled,
		})
		body := buildBody(api)
		if body.StreamOptions != nil {
			t.Fatalf("expected no stream_options, got %+v", body.StreamOptions)
		}
	})

	t.Run("includes streaming usage when the setting is omitted", func(t *testing.T) {
		api := openai_adapters.ConstructLlmAPI(openai_adapters.LLMConfig{
			Provider: "openai",
			APIKey:   testAPIKey,
		})
		body := buildBody(api)
		if body.StreamOptions == nil || !body.StreamOptions.IncludeUsage {
			t.Fatalf("expected stream_options.include_usage=true, got %+v", body.StreamOptions)
		}
	})
}
