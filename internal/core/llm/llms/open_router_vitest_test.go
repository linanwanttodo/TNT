// 文件用途：OpenRouter Anthropic 提示词缓存与 Gemini thought_signature 行为测试。
// 来源：core/llm/llms/OpenRouter.vitest.ts
package llms

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func openRouterTestAPIKey() string { return "test-key" }

func ephemeralCacheControl() map[string]any {
	return map[string]any{"type": "ephemeral"}
}

func cachedTextBlock(text string) []map[string]any {
	return []map[string]any{{
		"type":          "text",
		"text":          text,
		"cache_control": ephemeralCacheControl(),
	}}
}

func TestOpenRouterAnthropicCaching(t *testing.T) {
	t.Run("detects Anthropic models without throwing", func(t *testing.T) {
		llm := NewOpenRouter(core.LLMOptions{Model: "claude-sonnet-4-5", APIKey: openRouterTestAPIKey()})
		body := map[string]any{
			"model":    "claude-sonnet-4-5",
			"messages": []map[string]any{},
		}
		got := llm.ModifyChatBody(body)
		if got == nil {
			t.Fatal("ModifyChatBody returned nil")
		}
	})

	t.Run("adds cache_control to last two user messages when caching is enabled", func(t *testing.T) {
		llm := NewOpenRouter(core.LLMOptions{
			Model:  "anthropic/claude-sonnet-4.5",
			APIKey: openRouterTestAPIKey(),
			CacheBehavior: &core.CacheBehavior{
				CacheConversation:  ptr(true),
				CacheSystemMessage: ptr(false),
			},
		})
		body := map[string]any{
			"model": "anthropic/claude-sonnet-4.5",
			"messages": []map[string]any{
				{"role": "user", "content": "First message"},
				{"role": "assistant", "content": "Response"},
				{"role": "user", "content": "Second message"},
				{"role": "assistant", "content": "Another response"},
				{"role": "user", "content": "Third message"},
			},
		}
		modified := llm.ModifyChatBody(body)
		messages := modified["messages"].([]map[string]any)
		var users []map[string]any
		for _, msg := range messages {
			if msg["role"] == "user" {
				users = append(users, msg)
			}
		}
		if users[0]["content"] != "First message" {
			t.Errorf("first user content = %v, want plain string", users[0]["content"])
		}
		if !reflect.DeepEqual(users[1]["content"], cachedTextBlock("Second message")) {
			t.Errorf("second user content = %v", users[1]["content"])
		}
		if !reflect.DeepEqual(users[2]["content"], cachedTextBlock("Third message")) {
			t.Errorf("third user content = %v", users[2]["content"])
		}
	})

	t.Run("handles cache_control with system messages present", func(t *testing.T) {
		llm := NewOpenRouter(core.LLMOptions{
			Model:  "claude-sonnet-4-5",
			APIKey: openRouterTestAPIKey(),
			CacheBehavior: &core.CacheBehavior{
				CacheConversation:  ptr(true),
				CacheSystemMessage: ptr(true),
			},
		})
		body := map[string]any{
			"model": "claude-sonnet-4-5",
			"messages": []map[string]any{
				{"role": "system", "content": "You are a helpful assistant"},
				{"role": "user", "content": "First user message"},
				{"role": "assistant", "content": "First assistant response"},
				{"role": "user", "content": "Second user message"},
				{"role": "assistant", "content": "Second assistant response"},
				{"role": "user", "content": "Third user message"},
			},
		}
		modified := llm.ModifyChatBody(body)
		messages := modified["messages"].([]map[string]any)

		wantSystem := map[string]any{
			"role":    "system",
			"content": cachedTextBlock("You are a helpful assistant"),
		}
		if !reflect.DeepEqual(messages[0], wantSystem) {
			t.Errorf("system message = %v, want %v", messages[0], wantSystem)
		}
		var users []map[string]any
		for _, msg := range messages {
			if msg["role"] == "user" {
				users = append(users, msg)
			}
		}
		if users[0]["content"] != "First user message" {
			t.Errorf("first user content = %v", users[0]["content"])
		}
		if !reflect.DeepEqual(users[1]["content"], cachedTextBlock("Second user message")) {
			t.Errorf("second user content = %v", users[1]["content"])
		}
		if !reflect.DeepEqual(users[2]["content"], cachedTextBlock("Third user message")) {
			t.Errorf("third user content = %v", users[2]["content"])
		}
		if messages[2]["content"] != "First assistant response" {
			t.Errorf("first assistant content = %v", messages[2]["content"])
		}
		if messages[4]["content"] != "Second assistant response" {
			t.Errorf("second assistant content = %v", messages[4]["content"])
		}
	})

	t.Run("adds cache_control to system message when caching is enabled", func(t *testing.T) {
		llm := NewOpenRouter(core.LLMOptions{
			Model:  "claude-sonnet-4-5",
			APIKey: openRouterTestAPIKey(),
			CacheBehavior: &core.CacheBehavior{
				CacheConversation:  ptr(false),
				CacheSystemMessage: ptr(true),
			},
		})
		body := map[string]any{
			"model": "claude-sonnet-4-5",
			"messages": []map[string]any{
				{"role": "system", "content": "You are a helpful assistant"},
				{"role": "user", "content": "Hello"},
			},
		}
		modified := llm.ModifyChatBody(body)
		messages := modified["messages"].([]map[string]any)
		wantSystem := map[string]any{
			"role":    "system",
			"content": cachedTextBlock("You are a helpful assistant"),
		}
		if !reflect.DeepEqual(messages[0], wantSystem) {
			t.Errorf("system message = %v, want %v", messages[0], wantSystem)
		}
		wantUser := map[string]any{"role": "user", "content": "Hello"}
		if !reflect.DeepEqual(messages[1], wantUser) {
			t.Errorf("user message = %v, want %v", messages[1], wantUser)
		}
	})

	t.Run("handles array content correctly", func(t *testing.T) {
		llm := NewOpenRouter(core.LLMOptions{
			Model:  "claude-sonnet-4-5",
			APIKey: openRouterTestAPIKey(),
			CacheBehavior: &core.CacheBehavior{
				CacheConversation:  ptr(true),
				CacheSystemMessage: ptr(false),
			},
		})
		body := map[string]any{
			"model": "claude-sonnet-4-5",
			"messages": []map[string]any{
				{"role": "user", "content": []map[string]any{
					{"type": "text", "text": "First part"},
					{"type": "text", "text": "Second part"},
				}},
			},
		}
		modified := llm.ModifyChatBody(body)
		messages := modified["messages"].([]map[string]any)
		want := []map[string]any{
			{"type": "text", "text": "First part"},
			{"type": "text", "text": "Second part", "cache_control": ephemeralCacheControl()},
		}
		if !reflect.DeepEqual(messages[0]["content"], want) {
			t.Errorf("content = %v, want %v", messages[0]["content"], want)
		}
	})

	t.Run("does not modify messages for non-Anthropic models", func(t *testing.T) {
		llm := NewOpenRouter(core.LLMOptions{
			Model:  "gpt-4o",
			APIKey: openRouterTestAPIKey(),
			CacheBehavior: &core.CacheBehavior{
				CacheConversation:  ptr(true),
				CacheSystemMessage: ptr(true),
			},
		})
		original := []map[string]any{
			{"role": "system", "content": "System message"},
			{"role": "user", "content": "User message"},
		}
		body := map[string]any{
			"model":    "gpt-4o",
			"messages": original,
		}
		modified := llm.ModifyChatBody(body)
		if !reflect.DeepEqual(modified["messages"], original) {
			t.Errorf("messages were modified: %v", modified["messages"])
		}
	})
}
