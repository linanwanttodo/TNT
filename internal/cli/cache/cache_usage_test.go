// provider 缓存拆分测试：多字段拼写、缓存写算未命中、无输入计数不出比率。
//
// 来源：extensions/cli/src/cache/cacheUsage.test.ts
package cache_test

import (
	"math"
	"testing"

	corecache "github.com/linanwanttodo/TNT/internal/core/cache"
)

func intPtr2(value int) *int { return &value }

func closeTo(got, want, tolerance float64) bool {
	return math.Abs(got-want) <= tolerance
}

func TestProviderCacheSplit(t *testing.T) {
	reported := map[string]any{
		"promptTokens": 123_549,
		"promptTokensDetails": map[string]any{
			"cachedTokens":     98_560,
			"cacheWriteTokens": 0,
		},
	}

	t.Run("charges cache reads against reads, writes and uncached input", func(t *testing.T) {
		split := corecache.CacheSplitFromUsage(reported)
		if split == nil {
			t.Fatal("expected split")
		}
		if split.ReadTokens != 98_560 || split.WriteTokens != 0 || split.UncachedTokens != 24_989 ||
			split.MissTokens != 24_989 || split.TotalTokens != 123_549 {
			t.Fatalf("split = %+v", split)
		}
		if !closeTo(split.HitRate, 0.7977, 1e-4) {
			t.Errorf("hit rate = %v", split.HitRate)
		}
		if closeTo(split.HitRate*100, 98.3, 0.5) {
			t.Error("hit rate should not be computed over cached only")
		}
	})

	t.Run("reads Anthropic's raw stream fields with input_tokens as the uncached remainder", func(t *testing.T) {
		split := corecache.CacheSplitFromUsage(map[string]any{
			"input_tokens":                24_989,
			"cache_read_input_tokens":     98_560,
			"cache_creation_input_tokens": 0,
			"output_tokens":               2_377,
		})
		if split == nil || split.TotalTokens != 123_549 || !closeTo(split.HitRate, 0.7977, 1e-4) {
			t.Fatalf("split = %+v", split)
		}
	})

	t.Run("reads the normalized OpenAI and AI SDK spellings", func(t *testing.T) {
		openai := corecache.CacheSplitFromUsage(map[string]any{
			"prompt_tokens": 123_549,
			"prompt_tokens_details": map[string]any{
				"cached_tokens":     98_560,
				"cache_read_tokens": 98_560,
			},
		})
		if openai == nil || openai.TotalTokens != 123_549 || !closeTo(openai.HitRate, 0.7977, 1e-4) {
			t.Fatalf("openai split = %+v", openai)
		}

		aiSdk := corecache.CacheSplitFromUsage(map[string]any{
			"inputTokens":       123_549,
			"inputTokenDetails": map[string]any{"cacheReadTokens": 98_560},
		})
		if aiSdk == nil || aiSdk.TotalTokens != 123_549 || !closeTo(aiSdk.HitRate, 0.7977, 1e-4) {
			t.Fatalf("ai sdk split = %+v", aiSdk)
		}
	})

	t.Run("counts a cache write as a miss, not a hit", func(t *testing.T) {
		split := corecache.CacheSplitFromUsage(map[string]any{
			"promptTokens": 123_549,
			"promptTokensDetails": map[string]any{
				"cachedTokens":     98_560,
				"cacheWriteTokens": 2_000,
			},
		})
		if split == nil || split.UncachedTokens != 22_989 || split.MissTokens != 24_989 || !closeTo(split.HitRate, 0.7977, 1e-4) {
			t.Fatalf("split = %+v", split)
		}
	})

	t.Run("keeps a single round at its own nearly-full read rate", func(t *testing.T) {
		perRound := corecache.CacheSplitFromUsage(map[string]any{
			"prompt_tokens":         20_345,
			"prompt_tokens_details": map[string]any{"cached_tokens": 20_096},
		})
		if perRound == nil || !closeTo(perRound.HitRate, 0.9878, 1e-4) {
			t.Fatalf("per round = %+v", perRound)
		}
	})

	t.Run("returns nil when the provider reported no cache activity", func(t *testing.T) {
		if got := corecache.CacheSplitFromUsage(map[string]any{"promptTokens": 1_000, "promptTokensDetails": map[string]any{}}); got != nil {
			t.Fatalf("expected nil, got %+v", got)
		}
		if got := corecache.CacheSplitFromUsage(nil); got != nil {
			t.Fatalf("expected nil, got %+v", got)
		}
		if got := corecache.CacheSplitFromUsage(map[string]any{"promptTokens": 1_000}); got != nil {
			t.Fatalf("expected nil, got %+v", got)
		}
	})

	t.Run("does not invent a rate without an input count to divide by", func(t *testing.T) {
		if got := corecache.CacheSplitFromUsage(map[string]any{
			"promptTokensDetails": map[string]any{"cachedTokens": 900},
		}); got != nil {
			t.Fatalf("expected nil, got %+v", got)
		}
		read := 900
		write := 100
		if got := corecache.SplitCacheTokens(corecache.SplitCacheTokensInput{
			CacheReadTokens:  &read,
			CacheWriteTokens: &write,
		}); got != nil {
			t.Fatalf("expected nil without input tokens, got %+v", got)
		}
	})

	t.Run("treats a prompt total that excludes cache as the uncached remainder", func(t *testing.T) {
		input := 100
		read := 900
		write := 100
		split := corecache.SplitCacheTokens(corecache.SplitCacheTokensInput{
			InputTokens:      &input,
			CacheReadTokens:  &read,
			CacheWriteTokens: &write,
		})
		if split == nil {
			t.Fatal("expected split")
		}
		if split.UncachedTokens != 100 || split.TotalTokens != 1_100 || !closeTo(split.HitRate, 0.8182, 1e-4) {
			t.Fatalf("split = %+v", split)
		}
	})
}

func TestCacheHitRateFromTotal(t *testing.T) {
	if got := corecache.CacheHitRateFromTotal(1_000, 750); got != 0.75 {
		t.Errorf("rate = %v, want 0.75", got)
	}
	if got := corecache.CacheHitRateFromTotal(0, 0); got != 0 {
		t.Errorf("rate = %v, want 0", got)
	}
	if got := corecache.CacheHitRateFromTotal(100, 140); got != 1 {
		t.Errorf("rate = %v, want 1", got)
	}
}

var _ = intPtr2
