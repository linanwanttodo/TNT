// 会话缓存命中率下限测试：只看尾部轮次，命中率跌破下限时每会话只警告一次。
//
// 来源：extensions/cli/src/stream/usageTelemetry.cacheFloor.test.ts
package stream_test

import (
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/cache"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func recordCacheFloorRound(t *testing.T, key string, cachedTokens *int) {
	t.Helper()
	promptTokens := 4000
	fullUsage := map[string]any{
		"prompt_tokens":     promptTokens,
		"completion_tokens": 5,
		"total_tokens":      promptTokens + 5,
	}
	if cachedTokens != nil {
		fullUsage["prompt_tokens_details"] = map[string]any{"cached_tokens": *cachedTokens}
	}
	cacheKey := key
	corestream.RecordRoundAccounting(corestream.RecordRoundAccountingOptions{
		RequestStartTime: 1000,
		ResponseEndTime:  2000,
		InputTokens:      promptTokens,
		OutputTokens:     5,
		Model:            map[string]any{"model": "test-model"},
		FullUsage:        fullUsage,
		PromptCacheKey:   &cacheKey,
	})
}

func cacheFloorWarnCount(t *testing.T) int {
	t.Helper()
	data, err := os.ReadFile(util.GetSessionLogFilePath())
	if err != nil {
		return 0
	}
	return strings.Count(string(data), "Cache hit rate below floor")
}

var cacheFloorKeySeq atomic.Int64

func uniqueCacheFloorKey(base string) string {
	return base + "-" + strconv.FormatInt(cacheFloorKeySeq.Add(1), 10)
}

func TestSessionCacheHitFloor(t *testing.T) {
	intPtr := func(value int) *int { return &value }

	t.Run("warns once when the tail stops reading the cache", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		cache.ForgetCacheRounds()
		key := uniqueCacheFloorKey("floor-miss")
		for round := 0; round < cache.CacheHitTailRounds; round++ {
			recordCacheFloorRound(t, key, intPtr(100))
		}
		if got := cacheFloorWarnCount(t); got != 1 {
			t.Fatalf("warn calls = %d, want 1", got)
		}
		recordCacheFloorRound(t, key, intPtr(100))
		if got := cacheFloorWarnCount(t); got != 1 {
			t.Fatalf("warn calls after fourth round = %d, want 1", got)
		}
	})

	t.Run("stays quiet while the tail is reading the cache", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		cache.ForgetCacheRounds()
		key := uniqueCacheFloorKey("floor-hit")
		for round := 0; round < cache.CacheHitTailRounds; round++ {
			recordCacheFloorRound(t, key, intPtr(3960))
		}
		if got := cacheFloorWarnCount(t); got != 0 {
			t.Fatalf("warn calls = %d, want 0", got)
		}
	})

	t.Run("judges on the tail, not the average of a cold start", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		cache.ForgetCacheRounds()
		key := uniqueCacheFloorKey("floor-warmup")
		recordCacheFloorRound(t, key, intPtr(0))
		for round := 0; round < cache.CacheHitTailRounds; round++ {
			recordCacheFloorRound(t, key, intPtr(3960))
		}
		if got := cacheFloorWarnCount(t); got != 0 {
			t.Fatalf("warn calls = %d, want 0", got)
		}
	})

	t.Run("does not judge a provider that reports no cache activity at all", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		cache.ForgetCacheRounds()
		key := uniqueCacheFloorKey("floor-silent-provider")
		for round := 0; round < cache.CacheHitTailRounds; round++ {
			recordCacheFloorRound(t, key, nil)
		}
		if got := cacheFloorWarnCount(t); got != 0 {
			t.Fatalf("warn calls = %d, want 0", got)
		}
	})
}
