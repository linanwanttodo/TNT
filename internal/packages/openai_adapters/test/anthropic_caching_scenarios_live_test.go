// 本文件：Anthropic 提示缓存的 live 场景测试（工具往返、并行工具调用、长会话）。
// 来源：packages/openai-adapters/src/test/anthropic-caching-scenarios.live.test.ts
package test

import (
	"context"
	"os"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func scenarioAPI(t *testing.T) apis.BaseLlmApi {
	t.Helper()
	apiKey := os.Getenv("ANTHROPIC_API_KEY")
	if apiKey == "" {
		t.Skip("没有 ANTHROPIC_API_KEY，跳过 live 缓存场景测试")
	}
	return GetLlmAPI(t, openai_adapters.LLMConfig{Provider: "anthropic", APIKey: apiKey})
}

func scenarioSystem() string { return anthropicLongSystemMessage() }

// Scenario 1：工具调用往返（tool_use / tool_result 历史）下的缓存。
func TestAnthropicCachingScenarioToolUseRoundTrip(t *testing.T) {
	api := scenarioAPI(t)
	ctx := context.Background()
	const model = "claude-haiku-4-5-20251001"

	toolCall := apis.ChatCompletionMessageToolCall{
		ID:   "toolu_01abc",
		Type: "function",
		Function: apis.ToolCallFunction{
			Name:      "read_file",
			Arguments: `{"path":"src/services/user.ts"}`,
		},
	}
	messages := []apis.ChatCompletionMessageParam{
		{Role: "system", Content: scenarioSystem()},
		{Role: "user", Content: "Can you read the user service file?"},
		{Role: "assistant", ToolCalls: []apis.ChatCompletionMessageToolCall{toolCall}},
		{Role: "tool", ToolCallID: "toolu_01abc", Content: "export class UserService { /* ... */ }"},
		{Role: "user", Content: "What does the createUser method do?"},
	}

	response, err := api.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
		Model: model, Messages: messages, Tools: anthropicRealisticTools(), MaxTokens: intPtr(256),
	})
	if err != nil {
		t.Fatalf("Scenario 1 请求失败：%v", err)
	}
	if len(response.Choices) == 0 {
		t.Fatalf("choices 为空")
	}
	if response.Usage == nil || response.Usage.PromptTokensDetails == nil || response.Usage.PromptTokensDetails.CacheWriteTokens <= 0 {
		t.Fatalf("工具往返场景应写入缓存：%#v", response.Usage)
	}
}

// Scenario 3：8 轮长会话维持较高缓存命中率。
func TestAnthropicCachingScenarioLongConversation(t *testing.T) {
	api := scenarioAPI(t)
	ctx := context.Background()
	const model = "claude-haiku-4-5-20251001"

	exchanges := []string{
		"The error suggests that `req.headers.authorization` might be undefined. You need to add a null check before using it.",
		"Can you show me what the fix would look like in code?",
		"Here's the fix:\n```typescript\nconst authHeader = req.headers.authorization;\nif (!authHeader) {\n  return res.status(401).json({ error: 'Missing authorization header' });\n}\nconst token = authHeader.split(' ')[1];\n```",
		"That works but now I'm getting a different error: jwt.verify is throwing 'TokenExpiredError'. How should I handle that?",
		"You should wrap the jwt.verify call in a try-catch and handle TokenExpiredError specifically.",
		"Should I also handle the refresh token flow here or in a separate middleware?",
		"I'd recommend a separate middleware for refresh tokens. Keep the auth middleware focused on validating access tokens.",
		"Makes sense. One more thing - should I add rate limiting specifically to the refresh endpoint?",
	}

	messages := []apis.ChatCompletionMessageParam{
		{Role: "system", Content: scenarioSystem()},
		{Role: "user", Content: "I'm getting a TypeScript error in the auth middleware. The error is: Type 'string | undefined' is not assignable to type 'string'. How do I fix it?"},
	}

	lastRead := 0
	for i, exchange := range exchanges {
		messages = append(messages, apis.ChatCompletionMessageParam{Role: "assistant", Content: exchange})
		messages = append(messages, apis.ChatCompletionMessageParam{Role: "user", Content: "Please continue."})
		response, err := api.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
			Model: model, Messages: messages, Tools: anthropicRealisticTools(), MaxTokens: intPtr(128),
		})
		if err != nil {
			t.Fatalf("第 %d 轮请求失败：%v", i+1, err)
		}
		if len(response.Choices) == 0 {
			t.Fatalf("第 %d 轮 choices 为空", i+1)
		}
		if response.Usage != nil && response.Usage.PromptTokensDetails != nil {
			lastRead = response.Usage.PromptTokensDetails.CacheReadTokens
		}
		if i == 0 {
			continue
		}
		if lastRead <= 0 {
			t.Fatalf("第 %d 轮应命中缓存", i+1)
		}
	}
}
