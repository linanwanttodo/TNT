// 请求花费计算测试：Anthropic/OpenAI 价格表、缓存读写、边界与未知模型。
// 来源：core/util/calculateRequestCost.vitest.ts
package util

import (
	"math"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestCalculateRequestCost(t *testing.T) {
	type testCase struct {
		description      string
		provider         string
		model            string
		promptTokens     int
		completionTokens int
		cachedTokens     int
		cacheWriteTokens int
		expectedCost     *float64
		nullable         bool
	}
	ptr := func(v float64) *float64 { return &v }
	cases := []testCase{
		{"Claude 3.5 Sonnet basic usage", "anthropic", "claude-3-5-sonnet-20241022", 1000, 500, 0, 0, ptr(0.0105), false},
		{"Claude 3.5 Sonnet with cache reads", "anthropic", "claude-3-5-sonnet-20241022", 1000, 500, 2000, 0, ptr(0.0111), false},
		{"Claude 3.5 Sonnet with cache writes", "anthropic", "claude-3-5-sonnet-20241022", 1000, 500, 0, 300, ptr(0.011625), false},
		{"Claude 3.5 Sonnet (older version)", "anthropic", "claude-3-5-sonnet-20240620", 1000, 500, 0, 0, ptr(0.0105), false},
		{"Claude 3.5 Haiku", "anthropic", "claude-3-5-haiku-20241022", 1000, 500, 0, 0, ptr(0.0028), false},
		{"Claude 3 Haiku legacy", "anthropic", "claude-3-haiku-20240307", 1000, 500, 0, 0, ptr(0.000875), false},
		{"Claude 3 Opus", "anthropic", "claude-3-opus-20240229", 1000, 500, 0, 0, ptr(0.0525), false},
		{"Claude Opus 4.5 basic usage", "anthropic", "claude-opus-4-5-20251101", 1000, 500, 0, 0, ptr(0.0175), false},
		{"Claude Opus 4.5 latest (partial match)", "anthropic", "claude-opus-4-5-latest", 1000, 500, 0, 0, ptr(0.0175), false},
		{"Claude Opus 4.5 with cache reads", "anthropic", "claude-opus-4-5-20251101", 1000, 500, 2000, 0, ptr(0.0185), false},
		{"Claude Opus 4.5 with cache writes", "anthropic", "claude-opus-4-5-20251101", 1000, 500, 0, 300, ptr(0.019375), false},
		{"GPT-4 basic usage", "openai", "gpt-4", 1000, 500, 0, 0, ptr(0.06), false},
		{"GPT-4 Turbo", "openai", "gpt-4-turbo", 1000, 500, 0, 0, ptr(0.025), false},
		{"GPT-4o", "openai", "gpt-4o", 1000, 500, 0, 0, ptr(0.0075), false},
		{"GPT-4o-mini", "openai", "gpt-4o-mini", 1000, 500, 0, 0, ptr(0.00045), false},
		{"GPT-3.5 Turbo", "openai", "gpt-3.5-turbo-0125", 1000, 500, 0, 0, ptr(0.00125), false},
		{"Zero tokens", "anthropic", "claude-3-5-sonnet-20241022", 0, 0, 0, 0, ptr(0), false},
		{"Only input tokens", "anthropic", "claude-3-5-sonnet-20241022", 1000, 0, 0, 0, ptr(0.003), false},
		{"Only output tokens", "anthropic", "claude-3-5-sonnet-20241022", 0, 500, 0, 0, ptr(0.0075), false},
		{"Provider name case insensitive", "ANTHROPIC", "claude-3-5-sonnet-20241022", 1000, 500, 0, 0, ptr(0.0105), false},
		{"Unknown Anthropic model", "anthropic", "claude-unknown-model", 1000, 500, 0, 0, nil, true},
		{"Unknown provider", "google", "gemini-pro", 1000, 500, 0, 0, nil, true},
	}

	for _, tc := range cases {
		t.Run(tc.description, func(t *testing.T) {
			usage := core.Usage{PromptTokens: tc.promptTokens, CompletionTokens: tc.completionTokens}
			if tc.cachedTokens != 0 || tc.cacheWriteTokens != 0 {
				usage.PromptTokensDetails = &core.PromptTokensDetail{
					CachedTokens:     tc.cachedTokens,
					CacheWriteTokens: tc.cacheWriteTokens,
				}
			}
			result := CalculateRequestCost(tc.provider, tc.model, usage)
			if tc.nullable {
				if result != nil {
					t.Errorf("result = %+v, want nil", result)
				}
				return
			}
			if result == nil {
				t.Fatal("result = nil, want non-nil")
			}
			if math.Abs(result.Cost-*tc.expectedCost) > 1e-6 {
				t.Errorf("cost = %.9f, want %.9f", result.Cost, *tc.expectedCost)
			}
		})
	}
}

func TestModelTokenPrices(t *testing.T) {
	t.Run("returns the cache spread for a model the Anthropic table covers", func(t *testing.T) {
		got := ModelTokenPrices("anthropic", "claude-opus-4-6")
		want := TokenPrices{Input: 5, Output: 25, CacheWrite: 6.25, CacheRead: 0.5}
		if got == nil || *got != want {
			t.Errorf("prices = %+v, want %+v", got, want)
		}
		got = ModelTokenPrices("Anthropic", "claude-3-5-haiku-20241022")
		want = TokenPrices{Input: 0.8, Output: 4, CacheWrite: 1, CacheRead: 0.08}
		if got == nil || *got != want {
			t.Errorf("prices = %+v, want %+v", got, want)
		}
	})

	t.Run("prices models.dev models and leaves unknown models unset", func(t *testing.T) {
		if got := ModelTokenPrices("openai", "gpt-4o"); got == nil || got.Input != 2.5 || got.Output != 10 {
			t.Errorf("gpt-4o prices = %+v", got)
		}
		if got := ModelTokenPrices("anthropic", "some-local-model"); got != nil {
			t.Errorf("prices = %+v, want nil", got)
		}
	})
}
