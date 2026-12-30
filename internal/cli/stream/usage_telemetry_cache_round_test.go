// 每轮缓存基线记账测试：普通轮次记录缓存活动，压缩轮次重置基线。
//
// 来源：extensions/cli/src/stream/usageTelemetry.cacheRound.test.ts
package stream_test

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/cache"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func recordCacheRoundAccounting(t *testing.T, isCompacting bool) {
	t.Helper()
	key := "session-key"
	corestream.RecordRoundAccounting(corestream.RecordRoundAccountingOptions{
		RequestStartTime: 1000,
		ResponseEndTime:  2000,
		InputTokens:      4000,
		OutputTokens:     5,
		Model:            map[string]any{"model": "test-model"},
		FullUsage: map[string]any{
			"prompt_tokens":         4000,
			"completion_tokens":     5,
			"total_tokens":          4005,
			"prompt_tokens_details": map[string]any{"cached_tokens": 3900},
		},
		IsCompacting:   isCompacting,
		PromptCacheKey: &key,
	})
}

func TestRecordRoundAccountingCacheBaseline(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	cacheKey := "session-key"

	t.Run("records a turn round with its cache activity", func(t *testing.T) {
		cache.ForgetCacheRounds()
		recordCacheRoundAccounting(t, false)
		round := cache.RecallCacheRound(&cacheKey)
		if round == nil {
			t.Fatal("round = nil, want recorded round")
		}
		if round.InputTokens != 4000 {
			t.Fatalf("inputTokens = %d, want 4000", round.InputTokens)
		}
		if round.CacheReadTokens != 3900 {
			t.Fatalf("cacheReadTokens = %d, want 3900", round.CacheReadTokens)
		}
		if round.CacheWriteTokens != nil && *round.CacheWriteTokens != 0 {
			t.Fatalf("cacheWriteTokens = %v, want 0", *round.CacheWriteTokens)
		}
		if round.ReportedCache == nil || !*round.ReportedCache {
			t.Fatalf("reportedCache = %v, want true", round.ReportedCache)
		}
	})

	t.Run("resets the baseline for a compaction round", func(t *testing.T) {
		cache.ForgetCacheRounds()
		recordCacheRoundAccounting(t, false)
		if cache.RecallCacheRound(&cacheKey) == nil {
			t.Fatal("baseline was not recorded")
		}
		recordCacheRoundAccounting(t, true)
		if cache.RecallCacheRound(&cacheKey) != nil {
			t.Fatalf("baseline = %+v, want cleared", cache.RecallCacheRound(&cacheKey))
		}
	})
}
