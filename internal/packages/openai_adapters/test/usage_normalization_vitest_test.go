// 本文件：各 provider 用量的归一化与 Anthropic 用量换算测试。
// 来源：packages/openai-adapters/src/test/usage-normalization.vitest.ts
package test

import (
	"math"
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func intValue(p *int) int {
	if p == nil {
		return -1
	}
	return *p
}

func TestNormalizeUsageOpenAIChatSpelling(t *testing.T) {
	usage := openai_adapters.NormalizeUsage(map[string]any{
		"prompt_tokens":         float64(1000),
		"completion_tokens":     float64(20),
		"total_tokens":          float64(1020),
		"prompt_tokens_details": map[string]any{"cached_tokens": float64(800)},
	})
	if usage == nil || usage.PromptTokensDetails == nil {
		t.Fatalf("usage 为空")
	}
	expected := &apis.PromptTokensDetails{CachedTokens: 800, CacheReadTokens: 800}
	if !reflect.DeepEqual(usage.PromptTokensDetails, expected) {
		t.Fatalf("prompt_tokens_details = %#v，期望 %#v", usage.PromptTokensDetails, expected)
	}
}

func TestNormalizeUsageResponsesDetails(t *testing.T) {
	usage := openai_adapters.NormalizeUsage(map[string]any{
		"input_tokens":          float64(900),
		"output_tokens":         float64(40),
		"total_tokens":          float64(940),
		"input_tokens_details":  map[string]any{"cached_tokens": float64(700)},
		"output_tokens_details": map[string]any{"reasoning_tokens": float64(25)},
	})
	if usage == nil {
		t.Fatalf("usage 为空")
	}
	if usage.PromptTokens != 900 || usage.CompletionTokens != 40 {
		t.Fatalf("tokens = %d/%d", usage.PromptTokens, usage.CompletionTokens)
	}
	if usage.PromptTokensDetails == nil || usage.PromptTokensDetails.CacheReadTokens != 700 {
		t.Fatalf("cache_read_tokens = %#v", usage.PromptTokensDetails)
	}
	if usage.CompletionTokensDetails == nil || usage.CompletionTokensDetails.ReasoningTokens != 25 {
		t.Fatalf("reasoning_tokens = %#v", usage.CompletionTokensDetails)
	}
}

func TestNormalizeUsageGeminiMetadata(t *testing.T) {
	usage := openai_adapters.NormalizeUsage(map[string]any{
		"promptTokenCount":        float64(2000),
		"candidatesTokenCount":    float64(150),
		"totalTokenCount":         float64(2150),
		"cachedContentTokenCount": float64(1600),
		"thoughtsTokenCount":      float64(100),
	})
	if usage == nil || usage.PromptTokens != 2000 {
		t.Fatalf("usage = %#v", usage)
	}
	if usage.PromptTokensDetails == nil || usage.PromptTokensDetails.CacheReadTokens != 1600 {
		t.Fatalf("cache_read_tokens = %#v", usage.PromptTokensDetails)
	}
	if usage.CompletionTokensDetails == nil || usage.CompletionTokensDetails.ReasoningTokens != 100 {
		t.Fatalf("reasoning_tokens = %#v", usage.CompletionTokensDetails)
	}
}

func TestNormalizeUsageVercelCamelCase(t *testing.T) {
	usage := openai_adapters.NormalizeUsage(map[string]any{
		"inputTokens":      float64(500),
		"outputTokens":     float64(30),
		"cacheReadTokens":  float64(400),
		"cacheWriteTokens": float64(60),
	})
	if usage == nil || usage.TotalTokens != 530 {
		t.Fatalf("total_tokens 不符：%#v", usage)
	}
	expected := &apis.PromptTokensDetails{CachedTokens: 400, CacheReadTokens: 400, CacheWriteTokens: 60}
	if !reflect.DeepEqual(usage.PromptTokensDetails, expected) {
		t.Fatalf("prompt_tokens_details = %#v", usage.PromptTokensDetails)
	}
}

func TestNormalizeUsageNestedCamelCase(t *testing.T) {
	usage := openai_adapters.NormalizeUsage(map[string]any{
		"inputTokens":  float64(800),
		"outputTokens": float64(60),
		"totalTokens":  float64(860),
		"inputTokenDetails": map[string]any{
			"cacheReadTokens":  float64(500),
			"cacheWriteTokens": float64(90),
		},
		"outputTokenDetails": map[string]any{"reasoningTokens": float64(40)},
	})
	if usage == nil {
		t.Fatalf("usage 为空")
	}
	expected := &apis.PromptTokensDetails{CachedTokens: 500, CacheReadTokens: 500, CacheWriteTokens: 90}
	if !reflect.DeepEqual(usage.PromptTokensDetails, expected) {
		t.Fatalf("prompt_tokens_details = %#v", usage.PromptTokensDetails)
	}
	if usage.CompletionTokensDetails == nil || usage.CompletionTokensDetails.ReasoningTokens != 40 {
		t.Fatalf("reasoning_tokens = %#v", usage.CompletionTokensDetails)
	}
}

func TestNormalizeUsageDeepSeekSplit(t *testing.T) {
	usage := openai_adapters.NormalizeUsage(map[string]any{
		"prompt_tokens":            float64(4000),
		"completion_tokens":        float64(60),
		"total_tokens":             float64(4060),
		"prompt_cache_hit_tokens":  float64(3712),
		"prompt_cache_miss_tokens": float64(288),
	})
	expected := &apis.PromptTokensDetails{CachedTokens: 3712, CacheReadTokens: 3712}
	if usage == nil || !reflect.DeepEqual(usage.PromptTokensDetails, expected) {
		t.Fatalf("prompt_tokens_details 不符：%#v", usage)
	}
}

func TestNormalizeUsageAddsTotalWhenMissing(t *testing.T) {
	usage := openai_adapters.NormalizeUsage(map[string]any{
		"prompt_tokens":     float64(70),
		"completion_tokens": float64(8),
	})
	if usage == nil || usage.TotalTokens != 78 {
		t.Fatalf("total_tokens = %#v，期望 78", usage)
	}
}

func TestNormalizeUsageLeavesMissingFieldsEmpty(t *testing.T) {
	usage := openai_adapters.NormalizeUsage(map[string]any{"completion_tokens": float64(12)})
	if usage == nil {
		t.Fatalf("usage 为空")
	}
	if usage.PromptTokens != 0 || usage.CompletionTokens != 12 {
		t.Fatalf("tokens = %d/%d，期望 0/12（缺失字段不虚构值）", usage.PromptTokens, usage.CompletionTokens)
	}
	if usage.PromptTokensDetails != nil {
		t.Fatalf("prompt_tokens_details 应为空")
	}
}

func TestNormalizeUsageReturnsNilForNoCounts(t *testing.T) {
	for _, input := range []any{nil, map[string]any{}, map[string]any{"model": "gpt"}} {
		if got := openai_adapters.NormalizeUsage(input); got != nil {
			t.Fatalf("输入 %#v 应返回 nil，得到 %#v", input, got)
		}
	}
}

func TestNormalizeUsageIgnoresUnusableNumbers(t *testing.T) {
	usage := openai_adapters.NormalizeUsage(map[string]any{
		"prompt_tokens":     float64(-5),
		"completion_tokens": math.NaN(),
		"total_tokens":      "42",
	})
	if usage != nil {
		t.Fatalf("非法数字应被忽略，得到 %#v", usage)
	}
}

func TestAnthropicUsageMetersWholePrefix(t *testing.T) {
	usage := apis.AnthropicUsage(map[string]any{
		"input_tokens":                float64(12),
		"output_tokens":               float64(340),
		"cache_read_input_tokens":     float64(98000),
		"cache_creation_input_tokens": float64(1200),
	})
	if usage == nil {
		t.Fatalf("usage 为空")
	}
	if usage.PromptTokens != 99212 || usage.CompletionTokens != 340 || usage.TotalTokens != 99552 {
		t.Fatalf("tokens = %d/%d/%d", usage.PromptTokens, usage.CompletionTokens, usage.TotalTokens)
	}
	if usage.PromptTokensDetails == nil || usage.PromptTokensDetails.CacheReadTokens != 98000 || usage.PromptTokensDetails.CacheWriteTokens != 1200 {
		t.Fatalf("details = %#v", usage.PromptTokensDetails)
	}
}

func TestAnthropicUsageKeepsSmallUncachedRequest(t *testing.T) {
	usage := apis.AnthropicUsage(map[string]any{
		"input_tokens":  float64(30),
		"output_tokens": float64(4),
	})
	if usage == nil || usage.PromptTokens != 30 {
		t.Fatalf("usage = %#v", usage)
	}
	if usage.PromptTokensDetails != nil {
		t.Fatalf("无缓存时应无 details")
	}
}

func TestAnthropicUsageIgnoresNestedCacheCreationObject(t *testing.T) {
	usage := apis.AnthropicUsage(map[string]any{
		"input_tokens":  float64(20),
		"output_tokens": float64(5),
		"cache_creation": map[string]any{
			"ephemeral_5m_input_tokens": float64(300),
		},
	})
	if usage == nil || usage.PromptTokens != 20 {
		t.Fatalf("usage = %#v", usage)
	}
	if usage.PromptTokensDetails != nil {
		t.Fatalf("嵌套 cache_creation 不应影响 details：%#v", usage.PromptTokensDetails)
	}
}

func TestAnthropicUsageReturnsNilWithoutUsage(t *testing.T) {
	if usage := apis.AnthropicUsage(nil); usage != nil {
		t.Fatalf("nil 输入应返回 nil，得到 %#v", usage)
	}
}
