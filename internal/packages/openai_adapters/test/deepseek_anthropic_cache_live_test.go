// 本文件：DeepSeek Anthropic 兼容端点的自动前缀缓存 live 测试（按 API key 跳过）。
// 来源：packages/openai-adapters/src/test/deepseek-anthropic-cache.live.test.ts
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

func deepseekAnthropicSystemPrompt() string {
	lines := []string{
		"You are a coding assistant working inside a terminal-based agent loop.",
		"Read before editing. Prefer small reversible changes. Run the project's checks.",
		"The following rules are stable and must be identical on every turn.",
	}
	for i := 0; i < 120; i++ {
		lines = append(lines, fmt.Sprintf("Rule %d: keep the request prefix byte-identical, do not reorder tools, and report evidence with a path and line.", i+1))
	}
	return strings.Join(lines, "\n")
}

func TestDeepSeekAnthropicPromptCacheLive(t *testing.T) {
	apiKey := os.Getenv("DEEPSEEK_API_KEY")
	if apiKey == "" {
		t.Skip("没有 DEEPSEEK_API_KEY，跳过 live 缓存测试")
	}
	model := os.Getenv("DEEPSEEK_ANTHROPIC_MODEL")
	if model == "" {
		model = "deepseek-chat"
	}
	base := os.Getenv("DEEPSEEK_ANTHROPIC_BASE_URL")
	if base == "" {
		base = "https://api.deepseek.com/anthropic/v1/"
	}

	api := GetLlmAPI(t, openai_adapters.LLMConfig{Provider: "anthropic", APIKey: apiKey, APIBase: base})
	ctx := context.Background()
	systemMessage := deepseekAnthropicSystemPrompt()

	ask := func(question string) (*apis.ChatCompletion, error) {
		return api.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
			Model: model,
			Messages: []apis.ChatCompletionMessageParam{
				{Role: "system", Content: systemMessage},
				{Role: "user", Content: question},
			},
			MaxTokens: intPtr(24),
		})
	}

	first, err := ask("Reply with the word one.")
	if err != nil {
		t.Fatalf("第一轮失败：%v", err)
	}
	second, err := ask("Reply with the word two.")
	if err != nil {
		t.Fatalf("第二轮失败：%v", err)
	}
	if len(first.Choices) == 0 || len(second.Choices) == 0 {
		t.Fatalf("choices 为空")
	}
	if usageCacheRead(second.Usage) <= 0 {
		t.Fatalf("第二轮应读到前缀缓存：%#v", second.Usage)
	}
}
