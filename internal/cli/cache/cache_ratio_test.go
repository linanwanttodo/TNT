// 会话缓存命中率的计算测试。
//
// 来源：extensions/cli/src/cache/cacheRatio.test.ts
package cache_test

import (
	"math"
	"testing"

	clicache "github.com/linanwanttodo/TNT/internal/cli/cache"
	"github.com/linanwanttodo/TNT/internal/core"
)

func testUsage(overrides map[string]any) map[string]any {
	base := map[string]any{
		"totalCost":        0,
		"promptTokens":     0,
		"completionTokens": 0,
		"promptTokensDetails": map[string]any{
			"cachedTokens":     0,
			"cacheWriteTokens": 0,
		},
	}
	for key, value := range overrides {
		base[key] = value
	}
	return base
}

func TestGetCacheHitRatio(t *testing.T) {
	assertClose := func(t *testing.T, got *float64, want float64) {
		t.Helper()
		if got == nil {
			t.Fatalf("expected %v, got nil", want)
		}
		if math.Abs(*got-want) > 1e-9 {
			t.Fatalf("got %v, want %v", *got, want)
		}
	}

	t.Run("returns nil without usage", func(t *testing.T) {
		if got := clicache.GetCacheHitRatio(nil); got != nil {
			t.Fatalf("expected nil, got %v", *got)
		}
		var nilUsage *core.SessionUsage
		if got := clicache.GetCacheHitRatio(nilUsage); got != nil {
			t.Fatalf("expected nil for typed nil, got %v", *got)
		}
	})

	t.Run("returns nil when no cache tokens were reported", func(t *testing.T) {
		if got := clicache.GetCacheHitRatio(testUsage(map[string]any{"promptTokens": 1000})); got != nil {
			t.Fatalf("expected nil, got %v", *got)
		}
		if got := clicache.GetCacheHitRatio(testUsage(map[string]any{
			"promptTokensDetails": map[string]any{"cachedTokens": 0, "cacheWriteTokens": 0},
		})); got != nil {
			t.Fatalf("expected nil, got %v", *got)
		}
	})

	t.Run("uses promptTokens as the denominator when it covers the cached slice", func(t *testing.T) {
		got := clicache.GetCacheHitRatio(testUsage(map[string]any{
			"promptTokens": 1000,
			"promptTokensDetails": map[string]any{
				"cachedTokens":     750,
				"cacheWriteTokens": 0,
			},
		}))
		assertClose(t, got, 75)
	})

	t.Run("keeps the decimals the provider billed in", func(t *testing.T) {
		// 真实 DeepSeek 会话：196,729 提示词 token 里有 167,808 从缓存读。
		// 先四舍五入到整百分比、再在状态栏打印两位，就会与控制台数字不一致。
		got := clicache.GetCacheHitRatio(testUsage(map[string]any{
			"promptTokens": 196729,
			"promptTokensDetails": map[string]any{
				"cachedTokens":     167808,
				"cacheWriteTokens": 0,
			},
		}))
		assertClose(t, got, 85.3)
	})

	t.Run("falls back to cache totals when the prompt total excludes them", func(t *testing.T) {
		got := clicache.GetCacheHitRatio(testUsage(map[string]any{
			"promptTokens": 100,
			"promptTokensDetails": map[string]any{
				"cachedTokens":     900,
				"cacheWriteTokens": 100,
			},
		}))
		assertClose(t, got, 81.82)
	})

	t.Run("matches the provider's own split on a real twelve-request session", func(t *testing.T) {
		got := clicache.GetCacheHitRatio(testUsage(map[string]any{
			"promptTokens":     123549,
			"completionTokens": 2377,
			"promptTokensDetails": map[string]any{
				"cachedTokens":     98560,
				"cacheWriteTokens": 0,
			},
		}))
		assertClose(t, got, 79.77)
	})

	t.Run("never exceeds 100 percent", func(t *testing.T) {
		got := clicache.GetCacheHitRatio(testUsage(map[string]any{
			"promptTokens": 2000,
			"promptTokensDetails": map[string]any{
				"cachedTokens":     1500,
				"cacheWriteTokens": 1000,
			},
		}))
		assertClose(t, got, 33.33)
	})
}
