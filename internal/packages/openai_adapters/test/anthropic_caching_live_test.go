// 本文件：Anthropic 提示缓存的 live 测试（systemAndTools 策略，按 API key 跳过）。
// 来源：packages/openai-adapters/src/test/anthropic-caching.live.test.ts
package test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// anthropicLongSystemMessage 生成超过 Haiku 4.5 缓存下限（4096 token）的稳定前缀。
func anthropicLongSystemMessage() string {
	lines := []string{
		"You are an AI coding assistant integrated into a developer's IDE. You help with software engineering tasks including writing code, debugging, explaining code, and more.",
		"",
		"# Project structure",
	}
	for i := 0; i < 220; i++ {
		lines = append(lines, fmt.Sprintf("src/module_%03d/handler.go  // handles request family %d with validation and retries", i, i))
	}
	return strings.Join(lines, "\n")
}

func anthropicRealisticTools() []apis.ChatCompletionTool {
	return []apis.ChatCompletionTool{
		{
			Type: "function",
			Function: apis.ChatCompletionFunction{
				Name:        "read_file",
				Description: "Read the contents of a file at the given path. Use this when you need to examine existing files in the project. The output includes line numbers prefixed to each line (e.g., '1 | const x = 1'). When reading large files, you may want to specify a line range using the start_line and end_line parameters.",
				Parameters: map[string]any{
					"type":     "object",
					"required": []any{"path"},
					"properties": map[string]any{
						"path":       map[string]any{"type": "string", "description": "The path of the file to read, relative to the workspace root"},
						"start_line": map[string]any{"type": "number", "description": "The starting line number to read from (1-indexed, inclusive)"},
						"end_line":   map[string]any{"type": "number", "description": "The ending line number to read to (1-indexed, inclusive)"},
					},
				},
			},
		},
		{
			Type: "function",
			Function: apis.ChatCompletionFunction{
				Name:        "write_file",
				Description: "Write content to a file at the given path. If the file exists, it will be overwritten. If it doesn't exist, a new file will be created. Always provide the complete intended content of the file.",
				Parameters: map[string]any{
					"type":     "object",
					"required": []any{"path", "content"},
					"properties": map[string]any{
						"path":    map[string]any{"type": "string", "description": "The path of the file to write"},
						"content": map[string]any{"type": "string", "description": "The complete content to write"},
					},
				},
			},
		},
	}
}

func totalAnthropicInputTokens(usage *apis.CompletionUsage) int {
	if usage == nil {
		return 0
	}
	total := usage.PromptTokens
	if usage.PromptTokensDetails != nil {
		total += usage.PromptTokensDetails.CacheReadTokens + usage.PromptTokensDetails.CacheWriteTokens
	}
	return total
}

func TestAnthropicPromptCachingLive(t *testing.T) {
	apiKey := os.Getenv("ANTHROPIC_API_KEY")
	if apiKey == "" {
		t.Skip("没有 ANTHROPIC_API_KEY，跳过 live 缓存测试")
	}
	const model = "claude-haiku-4-5-20251001"

	api := GetLlmAPI(t, openai_adapters.LLMConfig{Provider: "anthropic", APIKey: apiKey})
	ctx := context.Background()
	systemMessage := anthropicLongSystemMessage()
	tools := anthropicRealisticTools()

	baseMessages := []apis.ChatCompletionMessageParam{
		{Role: "system", Content: systemMessage},
		{Role: "user", Content: "What is the project structure of this workspace? Give a brief summary."},
	}

	// Turn 1：首次请求写缓存，不应有缓存读。
	response1, err := api.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
		Model: model, Messages: baseMessages, Tools: tools, MaxTokens: intPtr(256),
	})
	if err != nil {
		t.Fatalf("Turn 1 失败：%v", err)
	}
	if len(response1.Choices) == 0 {
		t.Fatalf("Turn 1 choices 为空")
	}
	if response1.Usage == nil || response1.Usage.PromptTokensDetails == nil {
		t.Fatalf("Turn 1 缺少用量明细")
	}
	if response1.Usage.PromptTokensDetails.CacheWriteTokens <= 0 {
		t.Errorf("Turn 1 应写入缓存：%#v", response1.Usage.PromptTokensDetails)
	}
	if response1.Usage.PromptTokensDetails.CacheReadTokens != 0 {
		t.Errorf("Turn 1 不应有缓存读：%#v", response1.Usage.PromptTokensDetails)
	}

	turn1Content := "I can see the project structure."
	if response1.Choices[0].Message.Content != nil {
		turn1Content = *response1.Choices[0].Message.Content
	}

	// Turn 2：共享前缀应命中缓存。
	messages2 := append(append([]apis.ChatCompletionMessageParam{}, baseMessages...),
		apis.ChatCompletionMessageParam{Role: "assistant", Content: turn1Content},
		apis.ChatCompletionMessageParam{Role: "user", Content: "Now explain the authentication system in the core package."},
	)
	response2, err := api.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
		Model: model, Messages: messages2, Tools: tools, MaxTokens: intPtr(256),
	})
	if err != nil {
		t.Fatalf("Turn 2 失败：%v", err)
	}
	if response2.Usage == nil || response2.Usage.PromptTokensDetails == nil || response2.Usage.PromptTokensDetails.CacheReadTokens <= 0 {
		t.Fatalf("Turn 2 应读到缓存：%#v", response2.Usage)
	}
	turn2Content := "The auth system uses JWT."
	if len(response2.Choices) > 0 && response2.Choices[0].Message.Content != nil {
		turn2Content = *response2.Choices[0].Message.Content
	}

	// Turn 3：会话增长时缓存命中率仍应较高（> 30%）。
	messages3 := append(append([]apis.ChatCompletionMessageParam{}, messages2...),
		apis.ChatCompletionMessageParam{Role: "assistant", Content: turn2Content},
		apis.ChatCompletionMessageParam{Role: "user", Content: "How would you add a new API route for managing team memberships? Walk me through the steps."},
	)
	response3, err := api.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
		Model: model, Messages: messages3, Tools: tools, MaxTokens: intPtr(256),
	})
	if err != nil {
		t.Fatalf("Turn 3 失败：%v", err)
	}
	if response3.Usage == nil || response3.Usage.PromptTokensDetails == nil {
		t.Fatalf("Turn 3 缺少用量明细")
	}
	total := totalAnthropicInputTokens(response3.Usage)
	hitRate := 0.0
	if total > 0 {
		hitRate = float64(response3.Usage.PromptTokensDetails.CacheReadTokens) / float64(total)
	}
	if hitRate <= 0.3 {
		t.Fatalf("Turn 3 缓存命中率 = %.3f，期望 > 0.3", hitRate)
	}
}
