// 本文件：Anthropic 断点上限与预算测试（原 anthropicCacheBreakpointCap.test.ts 1:1 移植）。
package apis

import (
	"encoding/json"
	"strings"
	"testing"
)

const anthropicMaxBreakpoints = 4

func capMakeBody(parts map[string]any) map[string]any {
	body := map[string]any{
		"model":      "claude-sonnet-4-20250514",
		"max_tokens": 1024,
		"messages":   []any{},
	}
	for k, v := range parts {
		body[k] = v
	}
	return body
}

func capClone(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

func capTurns(count, chars int) []any {
	out := make([]any, 0, count)
	for index := 0; index < count; index++ {
		role := "user"
		if index%2 == 1 {
			role = "assistant"
		}
		out = append(out, map[string]any{
			"role": role,
			"content": []any{map[string]any{
				"type": "text",
				"text": "turn " + itoa(index) + " " + strings.Repeat("x", chars),
			}},
		})
	}
	return out
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	digits := ""
	for v > 0 {
		digits = string(rune('0'+v%10)) + digits
		v /= 10
	}
	return digits
}

func capSystemBlocks(count int) []any {
	out := make([]any, 0, count)
	for i := 0; i < count; i++ {
		out = append(out, map[string]any{"type": "text", "text": "system block " + itoa(i)})
	}
	return out
}

func capTools(count int) []any {
	out := make([]any, 0, count)
	for i := 0; i < count; i++ {
		out = append(out, map[string]any{
			"name":         "tool_" + itoa(i),
			"description":  "does something",
			"input_schema": map[string]any{"type": "object", "properties": map[string]any{}},
		})
	}
	return out
}

func capCountBreakpoints(body map[string]any) int {
	total := 0
	if system, ok := body["system"].([]any); ok {
		for _, block := range system {
			if m, ok := block.(map[string]any); ok && m["cache_control"] != nil {
				total++
			}
		}
	}
	if tools, ok := body["tools"].([]any); ok {
		for _, tool := range tools {
			if m, ok := tool.(map[string]any); ok && m["cache_control"] != nil {
				total++
			}
		}
	}
	if messages, ok := body["messages"].([]any); ok {
		for _, message := range messages {
			if m, ok := message.(map[string]any); ok {
				if content, ok := m["content"].([]any); ok {
					for _, block := range content {
						if bm, ok := block.(map[string]any); ok && bm["cache_control"] != nil {
							total++
						}
					}
				}
			}
		}
	}
	return total
}

func applyCapStrategy(t *testing.T, name string, body map[string]any) map[string]any {
	t.Helper()
	strategy := CachingStrategies[name]
	if strategy == nil {
		t.Fatalf("unknown caching strategy %q", name)
	}
	return strategy(body)
}

func TestCacheBreakpointCapUsesWholeBudget(t *testing.T) {
	result := applyCapStrategy(t, "systemAndTools", capMakeBody(map[string]any{
		"system":   capSystemBlocks(1),
		"tools":    capTools(3),
		"messages": capTurns(6, 30),
	}))
	if got := capCountBreakpoints(result); got != anthropicMaxBreakpoints {
		t.Errorf("breakpoints = %d, want %d", got, anthropicMaxBreakpoints)
	}
}

func TestCacheBreakpointCapStaysInsideCapWithSeveralSystemBlocks(t *testing.T) {
	result := applyCapStrategy(t, "systemAndTools", capMakeBody(map[string]any{
		"system":   capSystemBlocks(4),
		"tools":    capTools(2),
		"messages": capTurns(5, 30),
	}))
	if got := capCountBreakpoints(result); got > anthropicMaxBreakpoints {
		t.Errorf("breakpoints = %d, want <= %d", got, anthropicMaxBreakpoints)
	}
}

func TestCacheBreakpointCapIsIdempotent(t *testing.T) {
	body := applyCapStrategy(t, "systemAndTools", capMakeBody(map[string]any{
		"system":   capSystemBlocks(1),
		"tools":    capTools(2),
		"messages": capTurns(6, 30),
	}))
	afterStrategy := capCountBreakpoints(body)
	AddCacheControlToLastTwoUserMessages(body["messages"])
	AddCacheControlToLastTwoUserMessages(body["messages"])
	if got := capCountBreakpoints(body); got != afterStrategy {
		t.Errorf("breakpoints = %d, want %d", got, afterStrategy)
	}
}

func TestCacheBreakpointCapEveryStrategyInsideCap(t *testing.T) {
	hostile := capMakeBody(map[string]any{
		"system":   capSystemBlocks(5),
		"tools":    capTools(4),
		"messages": capTurns(8, 900),
	})
	for name := range CachingStrategies {
		cloned := capClone(t, hostile)
		result := applyCapStrategy(t, name, cloned)
		if got := capCountBreakpoints(result); got > anthropicMaxBreakpoints {
			t.Errorf("strategy %s produced %d breakpoints, want <= %d", name, got, anthropicMaxBreakpoints)
		}
	}
}

func TestCacheBreakpointSkipsTurnWithoutMarkerSlot(t *testing.T) {
	body := capMakeBody(map[string]any{
		"messages": []any{
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "first"}}},
			map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": "answer"}}},
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "second"}}},
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "image", "source": map[string]any{}}}},
		},
	})
	AddCacheControlToLastTwoUserMessages(body["messages"])
	if got := capCountBreakpoints(body); got != 2 {
		t.Errorf("breakpoints = %d, want 2", got)
	}
}

func TestOpenRouterConfigOnlySystemStaysInsideCap(t *testing.T) {
	openAI := &ChatCompletionCreateParams{
		Model: "claude-sonnet-4-20250514",
		Messages: []ChatCompletionMessageParam{
			{Role: "system", Content: "first system block"},
			{Role: "system", Content: "second system block"},
			{Role: "system", Content: "third system block"},
			{Role: "system", Content: "fourth system block"},
			{Role: "user", Content: "hello"},
			{Role: "assistant", Content: "hi"},
			{Role: "user", Content: "again"},
		},
	}
	ApplyAnthropicCachingToOpenRouterBody(openAI, "systemOnly", "")
	markers := 0
	for _, message := range openAI.Messages {
		if content, ok := message.Content.([]any); ok {
			for _, part := range content {
				if m, ok := part.(map[string]any); ok && m["cache_control"] != nil {
					markers++
				}
			}
		}
	}
	if markers <= 0 || markers > anthropicMaxBreakpoints {
		t.Errorf("markers = %d, want 1..%d", markers, anthropicMaxBreakpoints)
	}
}

func markersOnOpenAIBody(body *ChatCompletionCreateParams) int {
	total := 0
	for _, message := range body.Messages {
		if content, ok := message.Content.([]any); ok {
			for _, part := range content {
				if m, ok := part.(map[string]any); ok && m["cache_control"] != nil {
					total++
				}
			}
		}
	}
	for _, tool := range body.Tools {
		if tool.CacheControl != nil {
			total++
		}
	}
	return total
}

func openRouterPolicyRequest(withTools bool) *ChatCompletionCreateParams {
	body := &ChatCompletionCreateParams{
		Model: "claude-sonnet-4-20250514",
		Messages: []ChatCompletionMessageParam{
			{Role: "system", Content: "the stable head"},
			{Role: "user", Content: "first"},
			{Role: "assistant", Content: "answer"},
			{Role: "user", Content: "second"},
		},
	}
	if withTools {
		body.Tools = []ChatCompletionTool{
			{Type: "function", Function: ChatCompletionFunction{Name: "Read", Parameters: map[string]any{}}},
			{Type: "function", Function: ChatCompletionFunction{Name: "Search", Parameters: map[string]any{}}},
		}
	}
	return body
}

func TestOpenRouterKeepsToTwoBreakpointPolicy(t *testing.T) {
	body := openRouterPolicyRequest(true)
	ApplyAnthropicCachingToOpenRouterBody(body, "systemAndTools", "")
	if got := markersOnOpenAIBody(body); got <= 0 || got > AnthropicBreakpointsKept {
		t.Errorf("markers = %d, want 1..%d", got, AnthropicBreakpointsKept)
	}
}

func TestOpenRouterKeepsNewestTurnMarked(t *testing.T) {
	body := openRouterPolicyRequest(true)
	ApplyAnthropicCachingToOpenRouterBody(body, "systemAndTools", "")
	found := false
	for i := len(body.Messages) - 1; i >= 0; i-- {
		message := body.Messages[i]
		if message.Role == "user" {
			if content, ok := message.Content.([]any); ok {
				for _, part := range content {
					if m, ok := part.(map[string]any); ok && m["cache_control"] != nil {
						found = true
					}
				}
			}
			break
		}
	}
	if !found {
		t.Errorf("newest user turn should carry a marker: %#v", body.Messages)
	}
}

func TestDirectAnthropicRouteShipsPolicy(t *testing.T) {
	api := NewAnthropicApi(AnthropicConfig{
		LlmConfig:       LlmConfig{Provider: "anthropic", APIKey: "test-api-key"},
		CachingStrategy: CachingStrategySystemAndTools,
	})
	sent, err := api.convertBody(ChatCompletionCreateParams{
		Model: "claude-sonnet-4-5",
		Messages: []ChatCompletionMessageParam{
			{Role: "system", Content: "the stable head"},
			{Role: "user", Content: "Alpha"},
			{Role: "assistant", Content: "Response"},
			{Role: "user", Content: "Beta"},
			{Role: "assistant", Content: "Another"},
			{Role: "user", Content: "Gamma"},
		},
		Tools: []ChatCompletionTool{
			{Type: "function", Function: ChatCompletionFunction{Name: "toolA", Description: "d", Parameters: map[string]any{"type": "object", "properties": map[string]any{}}}},
			{Type: "function", Function: ChatCompletionFunction{Name: "toolB", Description: "d", Parameters: map[string]any{"type": "object", "properties": map[string]any{}}}},
		},
	})
	if err != nil {
		t.Fatalf("convertBody: %v", err)
	}
	total := CountCacheBreakpoints(sent)
	if total <= 0 || total > AnthropicBreakpointsKept {
		t.Errorf("breakpoints = %d, want 1..%d", total, AnthropicBreakpointsKept)
	}
	messageOnly := CountCacheBreakpoints(map[string]any{"messages": sent["messages"]})
	if messageOnly != 1 {
		t.Errorf("message breakpoints = %d, want 1", messageOnly)
	}
}

func TestDirectAnthropicRouteShipsNoneWhenStrategyOff(t *testing.T) {
	api := NewAnthropicApi(AnthropicConfig{
		LlmConfig:       LlmConfig{Provider: "anthropic", APIKey: "test-api-key"},
		CachingStrategy: CachingStrategyNone,
	})
	sent, err := api.convertBody(ChatCompletionCreateParams{
		Model: "claude-sonnet-4-5",
		Messages: []ChatCompletionMessageParam{
			{Role: "system", Content: "the stable head"},
			{Role: "user", Content: "Alpha"},
			{Role: "assistant", Content: "Response"},
			{Role: "user", Content: "Beta"},
		},
	})
	if err != nil {
		t.Fatalf("convertBody: %v", err)
	}
	if got := CountCacheBreakpoints(sent); got != 0 {
		t.Errorf("breakpoints = %d, want 0", got)
	}
}

func capMarkedTurns(count int) []any {
	turns := capTurns(count, 30)
	for _, raw := range turns {
		message := raw.(map[string]any)
		content := message["content"].([]any)
		for _, block := range content {
			block.(map[string]any)["cache_control"] = map[string]any{"type": "ephemeral"}
		}
	}
	return turns
}

func capMarkedBody() map[string]any {
	return capMakeBody(map[string]any{
		"system": []any{map[string]any{"type": "text", "text": "system", "cache_control": map[string]any{"type": "ephemeral"}}},
		"tools": []any{map[string]any{
			"name": "tool_0", "description": "does something",
			"input_schema":  map[string]any{"type": "object", "properties": map[string]any{}},
			"cache_control": map[string]any{"type": "ephemeral"},
		}},
		"messages": capMarkedTurns(5),
	})
}

func capKeptMessageIndexes(body map[string]any) []int {
	var indexes []int
	messages, _ := body["messages"].([]any)
	for index, raw := range messages {
		message, _ := raw.(map[string]any)
		content, _ := message["content"].([]any)
		for _, block := range content {
			if bm, ok := block.(map[string]any); ok && bm["cache_control"] != nil {
				indexes = append(indexes, index)
				break
			}
		}
	}
	return indexes
}

func indexesEqual(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCapBreakpointsBudgetTwo(t *testing.T) {
	result := CapBreakpointsForAnthropic(capMarkedBody(), 2)
	if got := capCountBreakpoints(result); got != 2 {
		t.Errorf("breakpoints = %d, want 2", got)
	}
	if got := capKeptMessageIndexes(result); !indexesEqual(got, []int{4}) {
		t.Errorf("kept messages = %v, want [4]", got)
	}
	tools, _ := result["tools"].([]any)
	if tools[0].(map[string]any)["cache_control"] == nil {
		t.Errorf("tool head should keep cache_control")
	}
}

func TestCapBreakpointsBudgetThree(t *testing.T) {
	result := CapBreakpointsForAnthropic(capMarkedBody(), 3)
	if got := capCountBreakpoints(result); got != 3 {
		t.Errorf("breakpoints = %d, want 3", got)
	}
	if got := capKeptMessageIndexes(result); !indexesEqual(got, []int{3, 4}) {
		t.Errorf("kept messages = %v, want [3 4]", got)
	}
}

func TestCapBreakpointsBudgetFour(t *testing.T) {
	result := CapBreakpointsForAnthropic(capMarkedBody(), 4)
	if got := capCountBreakpoints(result); got != 4 {
		t.Errorf("breakpoints = %d, want 4", got)
	}
	if got := capKeptMessageIndexes(result); !indexesEqual(got, []int{2, 3, 4}) {
		t.Errorf("kept messages = %v, want [2 3 4]", got)
	}
}

func TestAnthropicBreakpointBudget(t *testing.T) {
	if got := AnthropicBreakpointBudget(""); got != 2 {
		t.Errorf("default budget = %d, want 2", got)
	}
	t.Setenv("TNT_ANTHROPIC_BREAKPOINTS", "4")
	if got := AnthropicBreakpointBudgetFromEnv(); got != 4 {
		t.Errorf("env budget = %d, want 4", got)
	}
	t.Setenv("TNT_ANTHROPIC_BREAKPOINTS", "")
	for _, raw := range []string{"", "0", "5", "1.5", "x"} {
		if got := AnthropicBreakpointBudget(raw); got != 2 {
			t.Errorf("AnthropicBreakpointBudget(%q) = %d, want 2", raw, got)
		}
	}
}
