// 缓存命中下限守卫测试：默认下限、环境变量覆盖、非法值回退、尾部均值与阈值。
//
// 来源：extensions/cli/src/cache/cacheHitGuard.test.ts
package cache_test

import (
	"math"
	"testing"

	corecache "github.com/linanwanttodo/TNT/internal/core/cache"
)

func strRaw(value string) *string { return &value }

func TestCacheHitFloor(t *testing.T) {
	t.Run("starts from the rate a stable prefix can reach", func(t *testing.T) {
		if corecache.DefaultCacheHitFloor != 0.95 {
			t.Errorf("default floor = %v", corecache.DefaultCacheHitFloor)
		}
		if corecache.CacheHitTailRounds != 3 {
			t.Errorf("tail rounds = %v", corecache.CacheHitTailRounds)
		}
		if got := corecache.CacheHitFloor(nil); got != 0.95 {
			t.Errorf("floor = %v", got)
		}
	})

	t.Run("takes a ratio from the environment", func(t *testing.T) {
		t.Setenv("TNT_CACHE_HIT_FLOOR", "0.99")
		if got := corecache.CacheHitFloor(nil); got != 0.99 {
			t.Errorf("floor = %v, want 0.99", got)
		}
	})

	t.Run("falls back rather than accepting a value that is not a ratio", func(t *testing.T) {
		for _, raw := range []string{"", "0", "-0.1", "1.1", "not-a-number"} {
			value := raw
			if got := corecache.CacheHitFloor(&value); got != corecache.DefaultCacheHitFloor {
				t.Errorf("floor(%q) = %v, want default", raw, got)
			}
		}
		if got := corecache.CacheHitFloor(strRaw("1")); got != 1 {
			t.Errorf("floor(1) = %v, want 1", got)
		}
	})
}

func TestTailCacheHitRate(t *testing.T) {
	t.Run("measures only the tail", func(t *testing.T) {
		got := corecache.TailCacheHitRate([]float64{0.1, 0.2, 0.9, 0.91, 0.92})
		if got == nil || math.Abs(*got-0.91) > 1e-4 {
			t.Fatalf("tail = %v, want 0.91", got)
		}
	})

	t.Run("has no answer before the tail exists", func(t *testing.T) {
		if got := corecache.TailCacheHitRate([]float64{0.9, 0.95}); got != nil {
			t.Fatalf("expected nil, got %v", *got)
		}
		if corecache.MeetsCacheHitFloor([]float64{0.9, 0.95}) {
			t.Fatal("expected false without a tail")
		}
	})
}

func TestMeetsCacheHitFloor(t *testing.T) {
	t.Run("passes a warm tail", func(t *testing.T) {
		if !corecache.MeetsCacheHitFloor([]float64{0, 0.96, 0.97, 0.98}) {
			t.Error("expected warm tail to pass")
		}
	})

	t.Run("fails a tail that stopped reading the cache", func(t *testing.T) {
		drifted := []float64{0.97, 0.96, 0.2, 0.1, 0.05}
		got := corecache.TailCacheHitRate(drifted)
		if got == nil || math.Abs(*got-0.1167) > 1e-4 {
			t.Fatalf("tail = %v, want 0.1167", got)
		}
		if corecache.MeetsCacheHitFloor(drifted) {
			t.Error("expected drifted tail to fail")
		}
	})

	t.Run("honours an override", func(t *testing.T) {
		rates := []float64{0.96, 0.96, 0.96}
		if !corecache.MeetsCacheHitFloor(rates, 0.95) {
			t.Error("expected pass at 0.95")
		}
		if corecache.MeetsCacheHitFloor(rates, 0.99) {
			t.Error("expected fail at 0.99")
		}
	})
}
