// 本文件：CLI 工具格式（toChatBody 之后的形状）经 ai-sdk 适配器的 live 测试。
// 来源：packages/openai-adapters/src/test/cli-tools.test.ts
package test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func TestCLIToolFormat(t *testing.T) {
	apiKey := os.Getenv("OPENAI_API_KEY")
	if apiKey == "" {
		t.Skip("没有 OPENAI_API_KEY，跳过 CLI 工具格式测试")
	}
	api := GetLlmAPI(t, openai_adapters.LLMConfig{
		Provider: "ai-sdk",
		Model:    "openai/gpt-4o-mini",
		APIKey:   apiKey,
	})

	tools := []apis.ChatCompletionTool{{
		Type: "function",
		Function: apis.ChatCompletionFunction{
			Name:        "readFile",
			Description: "Use this tool if you need to view the contents of an existing file.",
			Parameters: map[string]any{
				"type":     "object",
				"required": []any{"filepath"},
				"properties": map[string]any{
					"filepath": map[string]any{
						"type":        "string",
						"description": "The path of the file to read. Can be a relative path (from workspace root), absolute path, tilde path (~/...), or file:// URI",
					},
				},
			},
		},
	}}

	cases := []struct {
		name    string
		message string
		tools   []apis.ChatCompletionTool
	}{
		{"带工具", "List the available tools you have access to.", tools},
		{"空工具数组", "Hello!", []apis.ChatCompletionTool{}},
		{"无工具", "Hello!", nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stream := api.ChatCompletionStream(context.Background(), apis.ChatCompletionCreateParams{
				Model:    "openai/gpt-4o-mini",
				Messages: []apis.ChatCompletionMessageParam{{Role: "user", Content: tc.message}},
				Tools:    tc.tools,
				Stream:   true,
			})
			var response strings.Builder
			for chunk := range stream.Ch {
				if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != nil {
					response.WriteString(*chunk.Choices[0].Delta.Content)
				}
			}
			if err := stream.ReadErr(); err != nil {
				t.Fatalf("流失败：%v", err)
			}
			if response.Len() == 0 {
				t.Errorf("响应为空")
			}
		})
	}
}
