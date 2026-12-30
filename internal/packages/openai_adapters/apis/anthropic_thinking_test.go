// 本文件：AnthropicThinkingConfig 的思考预算映射测试。
// 来源：packages/openai-adapters/src/apis/AnthropicThinking.test.ts
package apis

import (
	"reflect"
	"testing"
)

func thinkingBudgetOf(t *testing.T, body ChatCompletionCreateParams) any {
	t.Helper()
	config := AnthropicThinkingConfig(body)
	thinking, ok := config["thinking"].(map[string]any)
	if !ok {
		return nil
	}
	return thinking["budget_tokens"]
}

func TestAnthropicThinkingConfigNoReasoning(t *testing.T) {
	config := AnthropicThinkingConfig(ChatCompletionCreateParams{
		Model:     "claude-sonnet-4-6",
		Messages:  []ChatCompletionMessageParam{},
		MaxTokens: intPtrValue(32000),
	})
	if len(config) != 0 {
		t.Fatalf("无 reasoning 字段时应返回空配置，得到 %#v", config)
	}
}

func TestAnthropicThinkingConfigEffortBudget(t *testing.T) {
	cases := []struct {
		name     string
		maxTok   int
		extra    map[string]any
		want     any
		noConfig bool
	}{
		{"high", 32000, map[string]any{"reasoning_effort": "high"}, 16384, false},
		{"max 被 max_tokens 钳制", 4096, map[string]any{"reasoning_effort": "max"}, 3072, false},
		{"minimal 不低于 1024", 1024, map[string]any{"reasoning_effort": "minimal"}, 1024, false},
		{"显式 budget 生效", 64000, map[string]any{"reasoning_effort": "low", "reasoning_budget_tokens": float64(32000)}, 32000, false},
		{"reasoning=false 关闭", 32000, map[string]any{"reasoning": false, "reasoning_effort": "high"}, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := AnthropicThinkingConfig(ChatCompletionCreateParams{
				Model:     "claude-sonnet-4-6",
				Messages:  []ChatCompletionMessageParam{},
				MaxTokens: intPtrValue(tc.maxTok),
				Extra:     tc.extra,
			})
			if tc.noConfig {
				if len(config) != 0 {
					t.Fatalf("应返回空配置，得到 %#v", config)
				}
				return
			}
			want := map[string]any{"thinking": map[string]any{"type": "enabled", "budget_tokens": tc.want}}
			if !reflect.DeepEqual(config, want) {
				t.Fatalf("got %#v want %#v", config, want)
			}
		})
	}
}

func intPtrValue(v int) *int { return &v }
