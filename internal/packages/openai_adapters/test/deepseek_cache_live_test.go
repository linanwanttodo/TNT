// 本文件：DeepSeek（OpenAI 兼容）提示缓存的 live 测试（按 API key 跳过）。
// 来源：packages/openai-adapters/src/test/deepseek-cache.live.test.ts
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

func longCacheSystemMessage() string {
	lines := []string{
		"You are a coding assistant working inside a terminal-based agent loop.",
		"You read files before editing them, prefer small reversible changes, and",
		"run the project's own checks rather than assuming they pass.",
		"",
		"Conventions for this workspace:",
		"- Source lives under src/, tests under src/**/*.test.ts.",
		"- Every exported function carries a short comment describing its contract.",
		"- Errors are surfaced to the caller, never swallowed by a bare catch.",
		"- Long-running commands report progress through the tool that started them.",
		"",
		"Additional context that exists only to give the cached prefix some length:",
	}
	for i := 0; i < 80; i++ {
		lines = append(lines, fmt.Sprintf("Note %d: the agent records tool failures per tool name, not globally.", i))
	}
	return strings.Join(lines, "\n")
}

func cacheTestTools() []apis.ChatCompletionTool {
	return []apis.ChatCompletionTool{
		{
			Type: "function",
			Function: apis.ChatCompletionFunction{
				Name:        "read_file",
				Description: "Read the contents of a file at the given path. Use this when you need to examine existing files in the project. The output includes line numbers prefixed to each line. When reading large files, you may want to specify a line range using the start_line and end_line parameters.",
				Parameters: map[string]any{
					"type":     "object",
					"required": []any{"path"},
					"properties": map[string]any{
						"path":       map[string]any{"type": "string", "description": "The path of the file to read"},
						"start_line": map[string]any{"type": "number", "description": "Line to start from"},
						"end_line":   map[string]any{"type": "number", "description": "Line to end at"},
					},
				},
			},
		},
		{
			Type: "function",
			Function: apis.ChatCompletionFunction{
				Name:        "search",
				Description: "Search for a pattern across files using ripgrep. Provide a query and optionally a path glob. Returns matching lines with their file paths.",
				Parameters: map[string]any{
					"type":     "object",
					"required": []any{"query"},
					"properties": map[string]any{
						"query": map[string]any{"type": "string", "description": "The search pattern"},
						"glob":  map[string]any{"type": "string", "description": "Optional path glob"},
					},
				},
			},
		},
	}
}

func usageCacheRead(usage *apis.CompletionUsage) int {
	if usage == nil || usage.PromptTokensDetails == nil {
		return 0
	}
	if usage.PromptTokensDetails.CachedTokens > 0 {
		return usage.PromptTokensDetails.CachedTokens
	}
	return usage.PromptTokensDetails.CacheReadTokens
}

func TestDeepSeekPromptCacheLive(t *testing.T) {
	apiKey := os.Getenv("DEEPSEEK_API_KEY")
	if apiKey == "" {
		apiKey = os.Getenv("OPENAI_API_KEY")
	}
	if apiKey == "" {
		t.Skip("没有 DEEPSEEK_API_KEY / OPENAI_API_KEY，跳过 live 缓存测试")
	}
	model := os.Getenv("CACHE_TEST_MODEL")
	if model == "" {
		model = "deepseek-chat"
	}

	api := GetLlmAPI(t, openai_adapters.LLMConfig{Provider: "deepseek", APIKey: apiKey})
	ctx := context.Background()
	turns := []string{
		"In one short sentence, what is the purpose of a build cache?",
		"In one short sentence, what problem does a lock file solve?",
		"In one short sentence, why does a cache key include the model name?",
	}

	messages := []apis.ChatCompletionMessageParam{{Role: "system", Content: longCacheSystemMessage()}}
	reads := make([]int, 0, len(turns))
	for _, question := range turns {
		messages = append(messages, apis.ChatCompletionMessageParam{Role: "user", Content: question})
		response, err := api.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
			Model:     model,
			Messages:  messages,
			Tools:     cacheTestTools(),
			MaxTokens: intPtr(64),
		})
		if err != nil {
			t.Fatalf("请求失败：%v", err)
		}
		if len(response.Choices) == 0 {
			t.Fatalf("choices 为空")
		}
		reads = append(reads, usageCacheRead(response.Usage))
		content := ""
		if response.Choices[0].Message.Content != nil {
			content = *response.Choices[0].Message.Content
		}
		messages = append(messages, apis.ChatCompletionMessageParam{Role: "assistant", Content: content})
	}

	for i := 1; i < len(reads); i++ {
		if reads[i] <= 0 {
			t.Fatalf("第 %d 轮应读到缓存，reads=%v", i, reads)
		}
	}
}
