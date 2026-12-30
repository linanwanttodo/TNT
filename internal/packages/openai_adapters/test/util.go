// 本文件：适配器集成测试的公共辅助（构造 API、各类补全/向量化/重排断言）。
// 来源：packages/openai-adapters/src/test/util.ts
package test

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// TestConfigOptions 控制测试用例的跳过与用量断言。
type TestConfigOptions struct {
	SkipTools         bool
	ExpectUsage       bool
	SkipSystemMessage bool
}

// GetLlmAPI 按配置构造适配器；返回 nil 时测试失败。
func GetLlmAPI(t *testing.T, config openai_adapters.LLMConfig) apis.BaseLlmApi {
	t.Helper()
	api := openai_adapters.ConstructLlmAPI(config)
	if api == nil {
		t.Fatalf("Failed to construct LLM（provider=%s）", config.Provider)
	}
	return api
}

// TestEmbed 验证向量化返回结构。
func TestEmbed(t *testing.T, api apis.BaseLlmApi, model string) {
	t.Helper()
	ctx := context.Background()
	response, err := api.Embed(ctx, apis.EmbeddingCreateParams{
		Model: model,
		Input: []string{"This is a test", "Hello world!"},
	})
	if err != nil {
		t.Fatalf("embed 失败：%v", err)
	}
	if response.Model != model {
		t.Errorf("model = %q，期望 %q", response.Model, model)
	}
	if response.Object != "list" {
		t.Errorf("object = %q，期望 list", response.Object)
	}
	if len(response.Data) != 2 {
		t.Fatalf("data 数量 = %d，期望 2", len(response.Data))
	}
	for index, val := range response.Data {
		if val.Index != index {
			t.Errorf("data[%d].index = %d", index, val.Index)
		}
		if val.Object != "embedding" {
			t.Errorf("data[%d].object = %q", index, val.Object)
		}
		if len(val.Embedding) == 0 {
			t.Errorf("data[%d].embedding 为空", index)
		}
	}
}

// TestRerank 验证重排返回结构，且第一条得分高于第二条。
func TestRerank(t *testing.T, api apis.BaseLlmApi, model string) {
	t.Helper()
	ctx := context.Background()
	response, err := api.Rerank(ctx, apis.RerankCreateParams{
		Model: model,
		Query: "What is the capital of spain?",
		Documents: []string{
			"The capital of spain is Madrid",
			"The largest breed of dog is the Great Dane",
		},
	})
	if err != nil {
		t.Fatalf("rerank 失败：%v", err)
	}
	if response.Model != model || response.Object != "list" {
		t.Errorf("model/object = %q/%q", response.Model, response.Object)
	}
	if len(response.Data) != 2 {
		t.Fatalf("data 数量 = %d，期望 2", len(response.Data))
	}
	for index, val := range response.Data {
		if val.Index != index {
			t.Errorf("data[%d].index = %d", index, val.Index)
		}
	}
	if !(response.Data[0].RelevanceScore > response.Data[1].RelevanceScore) {
		t.Errorf("第一条得分应高于第二条：%v", response.Data)
	}
}

// TestFim 验证流式 FIM 补全返回非空文本。
func TestFim(t *testing.T, api apis.BaseLlmApi, model string) {
	t.Helper()
	ctx := context.Background()
	stream := api.FimStream(ctx, apis.FimCreateParamsStreaming{
		CompletionCreateParams: apis.CompletionCreateParams{
			Model:  model,
			Prompt: "This is a ",
			Stream: true,
		},
		Suffix: " .",
	})
	var completion strings.Builder
	for result := range stream.Ch {
		if len(result.Choices) == 0 {
			t.Errorf("choices 不应为空")
			continue
		}
		if result.Choices[0].Delta.Content != nil {
			completion.WriteString(*result.Choices[0].Delta.Content)
		}
	}
	if err := stream.ReadErr(); err != nil {
		t.Fatalf("fim 失败：%v", err)
	}
	if completion.Len() == 0 {
		t.Errorf("fim 结果为空")
	}
}

func expectUsage(t *testing.T, model string, usage *apis.CompletionUsage) {
	t.Helper()
	if usage == nil {
		t.Fatalf("usage 缺失")
	}
	if usage.CompletionTokens <= 0 || usage.PromptTokens <= 0 {
		t.Fatalf("usage tokens 应为正：%#v", usage)
	}
	if strings.Contains(model, "gemini-2.5") || strings.Contains(model, "gemini-2.0") {
		if usage.TotalTokens < usage.PromptTokens+usage.CompletionTokens {
			t.Fatalf("gemini 思考 token 下 total 应 >= prompt+completion")
		}
		return
	}
	if usage.TotalTokens != usage.PromptTokens+usage.CompletionTokens {
		t.Fatalf("total_tokens = %d，期望 %d", usage.TotalTokens, usage.PromptTokens+usage.CompletionTokens)
	}
}

// TestChat 跑聊天类集成测试（流式/非流式/system/tool call）。
func TestChat(t *testing.T, api apis.BaseLlmApi, model string, options *TestConfigOptions) {
	t.Helper()
	ctx := context.Background()
	if options == nil {
		options = &TestConfigOptions{}
	}

	t.Run("stream chat", func(t *testing.T) {
		stream := api.ChatCompletionStream(ctx, apis.ChatCompletionCreateParams{
			Model:    model,
			Messages: []apis.ChatCompletionMessageParam{{Role: "user", Content: "Hello! Who are you?"}},
			Stream:   true,
		})
		var completion strings.Builder
		var usage *apis.CompletionUsage
		for result := range stream.Ch {
			if len(result.Choices) > 0 && result.Choices[0].Delta.Content != nil {
				completion.WriteString(*result.Choices[0].Delta.Content)
			}
			if result.Usage != nil {
				usage = result.Usage
			} else if len(result.Choices) == 0 {
				t.Errorf("无 usage 的块不应有空 choices")
			}
		}
		if err := stream.ReadErr(); err != nil {
			t.Fatalf("流失败：%v", err)
		}
		if completion.Len() == 0 {
			t.Errorf("流式内容为空")
		}
		if options.ExpectUsage {
			expectUsage(t, model, usage)
		}
	})

	t.Run("stream multi-part chat with empty text", func(t *testing.T) {
		stream := api.ChatCompletionStream(ctx, apis.ChatCompletionCreateParams{
			Model: model,
			Messages: []apis.ChatCompletionMessageParam{{
				Role: "user",
				Content: []map[string]any{
					{"type": "text", "text": "Hello! Who are you?"},
					{"type": "text", "text": ""},
				},
			}},
			Stream: true,
		})
		var completion strings.Builder
		for result := range stream.Ch {
			if len(result.Choices) == 0 {
				continue
			}
			if result.Choices[0].Delta.Content != nil {
				completion.WriteString(*result.Choices[0].Delta.Content)
			}
		}
		if err := stream.ReadErr(); err != nil {
			t.Fatalf("流失败：%v", err)
		}
		if completion.Len() == 0 {
			t.Errorf("流式内容为空")
		}
	})

	t.Run("non-stream chat", func(t *testing.T) {
		response, err := api.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
			Model:    model,
			Messages: []apis.ChatCompletionMessageParam{{Role: "user", Content: "Hello! Who are you?"}},
		})
		if err != nil {
			t.Fatalf("非流式失败：%v", err)
		}
		if len(response.Choices) == 0 {
			t.Fatalf("choices 为空")
		}
		content := response.Choices[0].Message.Content
		if content == nil || len(*content) == 0 {
			t.Errorf("content 为空")
		}
		if options.ExpectUsage {
			expectUsage(t, model, response.Usage)
		}
	})

	t.Run("acknowledge system message", func(t *testing.T) {
		if options.SkipSystemMessage {
			return
		}
		response, err := api.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
			Model: model,
			Messages: []apis.ChatCompletionMessageParam{
				{Role: "system", Content: "Regardless of what is asked of you, your answer should start with 'RESPONSE: '."},
				{Role: "user", Content: "Who are you?"},
			},
		})
		if err != nil {
			t.Fatalf("非流式失败：%v", err)
		}
		if len(response.Choices) == 0 || response.Choices[0].Message.Content == nil {
			t.Fatalf("content 为空")
		}
		if !strings.HasPrefix(*response.Choices[0].Message.Content, "RESPONSE: ") {
			t.Errorf("回答未遵循 system 指令：%q", *response.Choices[0].Message.Content)
		}
	})

	if !options.SkipTools {
		t.Run("tool call works", func(t *testing.T) {
			stream := api.ChatCompletionStream(ctx, apis.ChatCompletionCreateParams{
				Model: model,
				Messages: []apis.ChatCompletionMessageParam{{
					Role:    "user",
					Content: "Hi, my name is Nate. Please call the say_hello function to respond to me.",
				}},
				Tools: []apis.ChatCompletionTool{{
					Type: "function",
					Function: apis.ChatCompletionFunction{
						Name:        "say_hello",
						Description: "Say Hello",
						Parameters: map[string]any{
							"type": "object",
							"properties": map[string]any{
								"name": map[string]any{"type": "string", "description": "The name of the person to greet"},
							},
						},
					},
				}},
				ToolChoice: map[string]any{
					"type":     "function",
					"function": map[string]any{"name": "say_hello"},
				},
				Stream: true,
			})
			var args strings.Builder
			firstChunk := true
			for chunk := range stream.Ch {
				if len(chunk.Choices) == 0 {
					continue
				}
				toolCalls := chunk.Choices[0].Delta.ToolCalls
				if len(toolCalls) == 0 {
					continue
				}
				toolCall := toolCalls[0]
				args.WriteString(toolCall.Function.Arguments)
				if len(toolCalls) != 1 {
					t.Errorf("tool_calls 数量 = %d，期望 1", len(toolCalls))
				}
				if firstChunk {
					firstChunk = false
					if toolCall.ID == "" {
						t.Errorf("首块应带工具调用 id")
					}
					if toolCall.Function.Name != "say_hello" {
						t.Errorf("工具名 = %q，期望 say_hello", toolCall.Function.Name)
					}
				}
			}
			if err := stream.ReadErr(); err != nil {
				t.Fatalf("流失败：%v", err)
			}
			if !strings.Contains(args.String(), "Nate") {
				t.Errorf("工具参数未包含 Nate：%s", args.String())
			}
		})
	}
}

// TestCompletion 验证文本补全（流式/非流式）。
func TestCompletion(t *testing.T, api apis.BaseLlmApi, model string) {
	t.Helper()
	ctx := context.Background()

	t.Run("stream complete", func(t *testing.T) {
		stream := api.CompletionStream(ctx, apis.CompletionCreateParams{
			Model:  model,
			Prompt: "Hello! Who are you?",
			Stream: true,
		})
		var completion strings.Builder
		for result := range stream.Ch {
			if len(result.Choices) == 0 {
				continue
			}
			completion.WriteString(result.Choices[0].Text)
		}
		if err := stream.ReadErr(); err != nil {
			t.Fatalf("流失败：%v", err)
		}
		if completion.Len() == 0 {
			t.Errorf("补全结果为空")
		}
	})

	t.Run("non-stream complete", func(t *testing.T) {
		response, err := api.CompletionNonStream(ctx, apis.CompletionCreateParams{
			Model:  model,
			Prompt: "Hello! Who are you?",
		})
		if err != nil {
			t.Fatalf("非流式失败：%v", err)
		}
		if len(response.Choices) == 0 || len(response.Choices[0].Text) == 0 {
			t.Errorf("补全结果为空")
		}
	})
}
