// 本文件：open_router.go 与 open_router_caching.go 的单元测试（原 OpenRouter.test.ts 1:1 移植）。
package apis

import (
	"encoding/json"
	"reflect"
	"testing"
)

func openRouterTestConfig(extra ...func(*OpenRouterConfig)) OpenRouterConfig {
	config := OpenRouterConfig{LlmConfig: LlmConfig{Provider: "openrouter", APIKey: "test-key"}}
	for _, apply := range extra {
		apply(&config)
	}
	return config
}

func jsonRoundTrip(t *testing.T, value any) any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

func TestOpenRouterAddsCacheControlToLastTwoUserMessages(t *testing.T) {
	api := NewOpenRouterApi(openRouterTestConfig())
	body := ChatCompletionCreateParams{
		Model: "anthropic/claude-sonnet-4-5",
		Messages: []ChatCompletionMessageParam{
			{Role: "user", Content: "First"},
			{Role: "assistant", Content: "Resp"},
			{Role: "user", Content: "Second"},
			{Role: "assistant", Content: "Resp 2"},
			{Role: "user", Content: "Third"},
		},
	}
	modified := api.ModifyChatBody(body)
	var users []ChatCompletionMessageParam
	for _, message := range modified.Messages {
		if message.Role == "user" {
			users = append(users, message)
		}
	}
	if users[0].Content != "First" {
		t.Errorf("first user content = %#v", users[0].Content)
	}
	wantMarked := func(text string) []any {
		return []any{map[string]any{"type": "text", "text": text, "cache_control": map[string]any{"type": "ephemeral", "ttl": "1h"}}}
	}
	if !reflect.DeepEqual(jsonRoundTrip(t, users[1].Content), jsonRoundTrip(t, wantMarked("Second"))) {
		t.Errorf("second user content = %#v", users[1].Content)
	}
	if !reflect.DeepEqual(jsonRoundTrip(t, users[2].Content), jsonRoundTrip(t, wantMarked("Third"))) {
		t.Errorf("third user content = %#v", users[2].Content)
	}
}

func TestOpenRouterAddsCacheControlToSystemViaStrategy(t *testing.T) {
	api := NewOpenRouterApi(openRouterTestConfig())
	body := ChatCompletionCreateParams{
		Model: "claude-3-5-sonnet-latest",
		Messages: []ChatCompletionMessageParam{
			{Role: "system", Content: "System message"},
			{Role: "user", Content: "Hi"},
		},
	}
	modified := api.ModifyChatBody(body)
	want := []any{map[string]any{"type": "text", "text": "System message", "cache_control": map[string]any{"type": "ephemeral", "ttl": "1h"}}}
	if !reflect.DeepEqual(jsonRoundTrip(t, modified.Messages[0].Content), jsonRoundTrip(t, want)) {
		t.Errorf("system content = %#v", modified.Messages[0].Content)
	}
	if !reflect.DeepEqual(modified.Messages[1].Content, body.Messages[1].Content) {
		t.Errorf("user content changed: %#v", modified.Messages[1].Content)
	}
}

func TestOpenRouterRespectsNoneStrategy(t *testing.T) {
	api := NewOpenRouterApi(openRouterTestConfig(func(c *OpenRouterConfig) { c.CachingStrategy = "none" }))
	body := ChatCompletionCreateParams{
		Model: "claude-3-5-sonnet-latest",
		Messages: []ChatCompletionMessageParam{
			{Role: "system", Content: "System"},
			{Role: "user", Content: "First"},
			{Role: "assistant", Content: "Resp"},
			{Role: "user", Content: "Second"},
		},
	}
	modified := api.ModifyChatBody(body)
	if modified.Messages[0].Content != "System" {
		t.Errorf("system content = %#v", modified.Messages[0].Content)
	}
	var users []ChatCompletionMessageParam
	for _, message := range modified.Messages {
		if message.Role == "user" {
			users = append(users, message)
		}
	}
	want := func(text string) []any {
		return []any{map[string]any{"type": "text", "text": text, "cache_control": map[string]any{"type": "ephemeral", "ttl": "1h"}}}
	}
	if !reflect.DeepEqual(jsonRoundTrip(t, users[0].Content), jsonRoundTrip(t, want("First"))) {
		t.Errorf("first user = %#v", users[0].Content)
	}
	if !reflect.DeepEqual(jsonRoundTrip(t, users[1].Content), jsonRoundTrip(t, want("Second"))) {
		t.Errorf("second user = %#v", users[1].Content)
	}
}

func TestOpenRouterLeavesNonAnthropicModelsAlone(t *testing.T) {
	api := NewOpenRouterApi(openRouterTestConfig())
	body := ChatCompletionCreateParams{
		Model: "gpt-4o",
		Messages: []ChatCompletionMessageParam{
			{Role: "system", Content: "System"},
			{Role: "user", Content: "Hello"},
		},
	}
	modified := api.ModifyChatBody(body)
	if !reflect.DeepEqual(modified.Messages, body.Messages) {
		t.Errorf("messages changed: %#v", modified.Messages)
	}
}

func TestOpenRouterMarksOnlyLastTextBlock(t *testing.T) {
	api := NewOpenRouterApi(openRouterTestConfig())
	body := ChatCompletionCreateParams{
		Model: "claude-3-5-sonnet-latest",
		Messages: []ChatCompletionMessageParam{{
			Role: "user",
			Content: []any{
				map[string]any{"type": "text", "text": "Part 1"},
				map[string]any{"type": "text", "text": "Part 2"},
			},
		}},
	}
	modified := api.ModifyChatBody(body)
	want := []any{
		map[string]any{"type": "text", "text": "Part 1"},
		map[string]any{"type": "text", "text": "Part 2", "cache_control": map[string]any{"type": "ephemeral", "ttl": "1h"}},
	}
	if !reflect.DeepEqual(jsonRoundTrip(t, modified.Messages[0].Content), jsonRoundTrip(t, want)) {
		t.Errorf("content = %#v", modified.Messages[0].Content)
	}
}

func TestApplyAnthropicCachingToOpenRouterBodySystemAndTools(t *testing.T) {
	body := &ChatCompletionCreateParams{
		Model: "anthropic/claude-sonnet-4-5",
		Messages: []ChatCompletionMessageParam{
			{Role: "system", Content: "You are helpful"},
			{Role: "user", Content: "Alpha"},
			{Role: "assistant", Content: "Response"},
			{Role: "user", Content: "Beta"},
			{Role: "assistant", Content: "Another"},
			{Role: "user", Content: "Gamma"},
		},
		Tools: []ChatCompletionTool{
			{Type: "function", Function: ChatCompletionFunction{Name: "toolA", Description: "desc", Parameters: map[string]any{"type": "object", "properties": map[string]any{}}}},
			{Type: "function", Function: ChatCompletionFunction{Name: "toolB", Description: "desc", Parameters: map[string]any{"type": "object", "properties": map[string]any{}}}},
		},
	}
	ApplyAnthropicCachingToOpenRouterBody(body, "systemAndTools", "")
	if body.Messages[0].Content != "You are helpful" {
		t.Errorf("system content = %#v", body.Messages[0].Content)
	}
	var users []ChatCompletionMessageParam
	for _, message := range body.Messages {
		if message.Role == "user" {
			users = append(users, message)
		}
	}
	if users[0].Content != "Alpha" || users[1].Content != "Beta" {
		t.Errorf("older users should stay strings: %#v / %#v", users[0].Content, users[1].Content)
	}
	wantGamma := []any{map[string]any{"type": "text", "text": "Gamma", "cache_control": map[string]any{"type": "ephemeral"}}}
	if !reflect.DeepEqual(jsonRoundTrip(t, users[2].Content), jsonRoundTrip(t, wantGamma)) {
		t.Errorf("gamma content = %#v", users[2].Content)
	}
	if body.Tools[0].CacheControl != nil {
		t.Errorf("first tool should not carry cache_control")
	}
	if !reflect.DeepEqual(body.Tools[1].CacheControl, map[string]any{"type": "ephemeral"}) {
		t.Errorf("last tool cache_control = %#v", body.Tools[1].CacheControl)
	}
}

func TestApplyAnthropicCachingToOpenRouterBodyNoneStrategy(t *testing.T) {
	body := &ChatCompletionCreateParams{
		Model: "anthropic/claude-sonnet-4-5",
		Messages: []ChatCompletionMessageParam{
			{Role: "system", Content: "Stay focused"},
			{Role: "user", Content: "Question"},
			{Role: "assistant", Content: "Answer"},
			{Role: "user", Content: "Follow up"},
		},
	}
	ApplyAnthropicCachingToOpenRouterBody(body, "none", "")
	if body.Messages[0].Content != "Stay focused" {
		t.Errorf("system content = %#v", body.Messages[0].Content)
	}
	want := func(text string) []any {
		return []any{map[string]any{"type": "text", "text": text, "cache_control": map[string]any{"type": "ephemeral"}}}
	}
	if !reflect.DeepEqual(jsonRoundTrip(t, body.Messages[1].Content), jsonRoundTrip(t, want("Question"))) {
		t.Errorf("question = %#v", body.Messages[1].Content)
	}
	if !reflect.DeepEqual(jsonRoundTrip(t, body.Messages[3].Content), jsonRoundTrip(t, want("Follow up"))) {
		t.Errorf("follow up = %#v", body.Messages[3].Content)
	}
}

func TestApplyAnthropicCachingMarksFinalTextSegment(t *testing.T) {
	body := &ChatCompletionCreateParams{
		Model: "anthropic/claude-sonnet-4-5",
		Messages: []ChatCompletionMessageParam{
			{Role: "user", Content: []any{
				map[string]any{"type": "text", "text": "Part 1"},
				map[string]any{"type": "text", "text": "Part 2"},
			}},
			{Role: "user", Content: []any{
				map[string]any{"type": "text", "text": "Segment A"},
				map[string]any{"type": "text", "text": "Segment B"},
			}},
		},
	}
	ApplyAnthropicCachingToOpenRouterBody(body, "systemAndTools", "")
	wantFirst := []any{
		map[string]any{"type": "text", "text": "Part 1"},
		map[string]any{"type": "text", "text": "Part 2", "cache_control": map[string]any{"type": "ephemeral"}},
	}
	wantSecond := []any{
		map[string]any{"type": "text", "text": "Segment A"},
		map[string]any{"type": "text", "text": "Segment B", "cache_control": map[string]any{"type": "ephemeral"}},
	}
	if !reflect.DeepEqual(jsonRoundTrip(t, body.Messages[0].Content), jsonRoundTrip(t, wantFirst)) {
		t.Errorf("first = %#v", body.Messages[0].Content)
	}
	if !reflect.DeepEqual(jsonRoundTrip(t, body.Messages[1].Content), jsonRoundTrip(t, wantSecond)) {
		t.Errorf("second = %#v", body.Messages[1].Content)
	}
}
