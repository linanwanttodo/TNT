// 本文件：Vercel AI SDK 适配器与原生适配器的 live 契约兼容测试。
// 来源：packages/openai-adapters/src/test/vercel-sdk.test.ts
package test

import (
	"context"
	"os"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

type aiSdkTestConfig struct {
	aiSdkProviderID string
	model           string
	apiKey          string
	apiBase         string
	skipTools       bool
	expectUsage     bool
	skipSystemMsg   bool
}

func testAiSdkProvider(t *testing.T, config aiSdkTestConfig) {
	t.Helper()
	fullModel := config.aiSdkProviderID + "/" + config.model
	t.Run(fullModel, func(t *testing.T) {
		api := GetLlmAPI(t, openai_adapters.LLMConfig{
			Provider: "ai-sdk",
			Model:    fullModel,
			APIKey:   config.apiKey,
			APIBase:  config.apiBase,
		})
		TestChat(t, api, fullModel, &TestConfigOptions{
			SkipTools:         config.skipTools,
			ExpectUsage:       false, // Vercel fullStream 用量不可靠，与原测试一致关闭
			SkipSystemMessage: config.skipSystemMsg,
		})
	})
}

func TestVercelAISDKProviders(t *testing.T) {
	if openaiKey := os.Getenv("OPENAI_API_KEY"); openaiKey != "" {
		t.Run("OpenAI with AI SDK", func(t *testing.T) {
			testAiSdkProvider(t, aiSdkTestConfig{aiSdkProviderID: "openai", model: "gpt-4o-mini", apiKey: openaiKey})
			testAiSdkProvider(t, aiSdkTestConfig{aiSdkProviderID: "openai", model: "gpt-4o", apiKey: openaiKey})
		})
	} else {
		t.Run("OpenAI with AI SDK", func(t *testing.T) { t.Skip("没有 OPENAI_API_KEY") })
	}
	if anthropicKey := os.Getenv("ANTHROPIC_API_KEY"); anthropicKey != "" {
		t.Run("Anthropic with AI SDK", func(t *testing.T) {
			testAiSdkProvider(t, aiSdkTestConfig{aiSdkProviderID: "anthropic", model: "claude-haiku-4-5", apiKey: anthropicKey})
			testAiSdkProvider(t, aiSdkTestConfig{aiSdkProviderID: "anthropic", model: "claude-sonnet-4-5", apiKey: anthropicKey})
		})
	} else {
		t.Run("Anthropic with AI SDK", func(t *testing.T) { t.Skip("没有 ANTHROPIC_API_KEY") })
	}
}

func TestVercelAISDKContractCompatibility(t *testing.T) {
	apiKey := os.Getenv("OPENAI_API_KEY")
	if apiKey == "" {
		t.Skip("没有 OPENAI_API_KEY，跳过契约兼容测试")
	}
	ctx := context.Background()
	prompt := "Say 'Hello World' and nothing else."

	t.Run("streaming output format matches", func(t *testing.T) {
		originalApi := GetLlmAPI(t, openai_adapters.LLMConfig{Provider: "openai", APIKey: apiKey})
		aiSdkApi := GetLlmAPI(t, openai_adapters.LLMConfig{Provider: "ai-sdk", Model: "openai/gpt-4o-mini", APIKey: apiKey})

		originalChunks := collectStream(t, originalApi, "gpt-4o-mini", prompt)
		aiSdkChunks := collectStream(t, aiSdkApi, "openai/gpt-4o-mini", prompt)

		if len(originalChunks) == 0 || len(aiSdkChunks) == 0 {
			t.Fatalf("流输出为空：%d/%d", len(originalChunks), len(aiSdkChunks))
		}
		for _, chunk := range originalChunks {
			if chunk.Object != "chat.completion.chunk" {
				t.Errorf("original object = %q", chunk.Object)
			}
		}
		for _, chunk := range aiSdkChunks {
			if chunk.Object != "chat.completion.chunk" {
				t.Errorf("ai-sdk object = %q", chunk.Object)
			}
		}
		if findUsageChunk(originalChunks) == nil || findUsageChunk(aiSdkChunks) == nil {
			t.Errorf("两边都应带 usage 块")
		}
	})

	t.Run("non-streaming output format matches", func(t *testing.T) {
		originalApi := GetLlmAPI(t, openai_adapters.LLMConfig{Provider: "openai", APIKey: apiKey})
		aiSdkApi := GetLlmAPI(t, openai_adapters.LLMConfig{Provider: "ai-sdk", Model: "openai/gpt-4o-mini", APIKey: apiKey})

		originalResponse, err := originalApi.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
			Model:    "gpt-4o-mini",
			Messages: []apis.ChatCompletionMessageParam{{Role: "user", Content: prompt}},
		})
		if err != nil {
			t.Fatalf("original 请求失败：%v", err)
		}
		aiSdkResponse, err := aiSdkApi.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
			Model:    "openai/gpt-4o-mini",
			Messages: []apis.ChatCompletionMessageParam{{Role: "user", Content: prompt}},
		})
		if err != nil {
			t.Fatalf("ai-sdk 请求失败：%v", err)
		}
		if originalResponse.Object != "chat.completion" || aiSdkResponse.Object != "chat.completion" {
			t.Errorf("object = %q/%q", originalResponse.Object, aiSdkResponse.Object)
		}
		if len(originalResponse.Choices) != 1 || len(aiSdkResponse.Choices) != 1 {
			t.Errorf("choices 数量 = %d/%d", len(originalResponse.Choices), len(aiSdkResponse.Choices))
		}
		if originalResponse.Usage == nil || aiSdkResponse.Usage == nil {
			t.Errorf("usage 缺失")
		}
	})
}

func collectStream(t *testing.T, api apis.BaseLlmApi, model, prompt string) []apis.ChatCompletionChunk {
	t.Helper()
	stream := api.ChatCompletionStream(context.Background(), apis.ChatCompletionCreateParams{
		Model:    model,
		Messages: []apis.ChatCompletionMessageParam{{Role: "user", Content: prompt}},
		Stream:   true,
	})
	chunks := make([]apis.ChatCompletionChunk, 0)
	for chunk := range stream.Ch {
		chunks = append(chunks, chunk)
	}
	if err := stream.ReadErr(); err != nil {
		t.Fatalf("流失败：%v", err)
	}
	return chunks
}

func findUsageChunk(chunks []apis.ChatCompletionChunk) *apis.CompletionUsage {
	for i := range chunks {
		if chunks[i].Usage != nil {
			return chunks[i].Usage
		}
	}
	return nil
}
