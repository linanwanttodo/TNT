// 缓存预热报告段的渲染测试：快照与 TS 内联快照逐字符一致。
//
// 来源：extensions/cli/src/cache/cacheWarmingReport.test.ts
package cache

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func reportTestTTL() *float64 { return fptr(testTTL) }

func TestCacheWarmingReportLines(t *testing.T) {
	previousLocale := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previousLocale) })

	t.Run("renders a warm decision with its numbers", func(t *testing.T) {
		lines := CacheWarmingReportLines(CacheWarmingReportInput{
			PromptTokens: 120_000,
			HitRate:      fptr(0.92),
			TTLMs:        reportTestTTL(),
			Decision: EvaluateCacheWarming(CacheWarmingCandidate{
				PromptTokens:            120_000,
				Prices:                  opusPrices(),
				TTLMs:                   reportTestTTL(),
				ContinuationProbability: fptr(1),
				HistoricalHitRate:       fptr(0.92),
			}),
		})
		want := strings.Join([]string{
			"Cache warming: warm, expected savings $0.5748",
			"  Prompt 120,000 tokens, cache lifetime 5m, session remaining unknown (one refresh window assumed)",
			"  Refresh 1 x $0.0600 = $0.0600; a miss costs $0.6900 more",
			"  Continuation 100.0%, hit rate 92.0%, savings $0.5748 against a $0.0500 floor",
		}, "\n")
		if got := strings.Join(lines, "\n"); got != want {
			t.Errorf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("renders a stop below the floor with the amount that missed it", func(t *testing.T) {
		lines := CacheWarmingReportLines(CacheWarmingReportInput{
			PromptTokens: 10_000,
			HitRate:      fptr(0.95),
			TTLMs:        reportTestTTL(),
			Decision: EvaluateCacheWarming(CacheWarmingCandidate{
				PromptTokens:            10_000,
				Prices:                  opusPrices(),
				TTLMs:                   reportTestTTL(),
				ContinuationProbability: fptr(1),
				HistoricalHitRate:       fptr(0.95),
			}),
		})
		want := strings.Join([]string{
			"Cache warming: no warm, expected savings below the floor",
			"  Prompt 10,000 tokens, cache lifetime 5m, session remaining unknown (one refresh window assumed)",
			"  Refresh 1 x $0.0050 = $0.0050; a miss costs $0.0575 more",
			"  Continuation 100.0%, hit rate 95.0%, savings $0.0496 against a $0.0500 floor",
		}, "\n")
		if got := strings.Join(lines, "\n"); got != want {
			t.Errorf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("renders a long session's refresh plan", func(t *testing.T) {
		lines := CacheWarmingReportLines(CacheWarmingReportInput{
			PromptTokens:       100_000,
			HitRate:            fptr(0.9),
			TTLMs:              reportTestTTL(),
			RemainingSessionMs: fptr(1_500_000),
			Decision: EvaluateCacheWarming(CacheWarmingCandidate{
				PromptTokens:            100_000,
				Prices:                  opusPrices(),
				TTLMs:                   reportTestTTL(),
				RemainingSessionMs:      fptr(1_500_000),
				ContinuationProbability: fptr(1),
				HistoricalHitRate:       fptr(0.9),
			}),
		})
		want := strings.Join([]string{
			"Cache warming: warm, expected savings $2.8048",
			"  Prompt 100,000 tokens, cache lifetime 5m, session remaining 25m",
			"  Refresh 6 x $0.0500 = $0.3002; a miss costs $0.5750 more",
			"  Continuation 100.0%, hit rate 90.0%, savings $2.8048 against a $0.0500 floor",
		}, "\n")
		if got := strings.Join(lines, "\n"); got != want {
			t.Errorf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("renders a session that ends before the entry expires", func(t *testing.T) {
		lines := CacheWarmingReportLines(CacheWarmingReportInput{
			PromptTokens:       100_000,
			TTLMs:              reportTestTTL(),
			RemainingSessionMs: fptr(120_000),
			Decision: EvaluateCacheWarming(CacheWarmingCandidate{
				PromptTokens:       100_000,
				Prices:             opusPrices(),
				TTLMs:              reportTestTTL(),
				RemainingSessionMs: fptr(120_000),
			}),
		})
		want := strings.Join([]string{
			"Cache warming: no warm, the session ends before the entry expires, so there is nothing to extend",
			"  Prompt 100,000 tokens, cache lifetime 5m, session remaining 2m",
			"  No refresh inside this session; a miss costs $0.5750 more",
			"  Continuation 15.0%, hit rate unknown, savings $0.0000 against a $0.0500 floor",
		}, "\n")
		if got := strings.Join(lines, "\n"); got != want {
			t.Errorf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("leads with the prefix state the last request reported", func(t *testing.T) {
		lines := CacheWarmingReportLines(CacheWarmingReportInput{
			PromptTokens: 100_000,
			HitRate:      fptr(0.4),
			TTLMs:        reportTestTTL(),
			PrefixState:  &CacheWarmingPrefixState{State: "invalidated", Reasons: []string{"tools"}},
			Decision: EvaluateCacheWarming(CacheWarmingCandidate{
				PromptTokens:      100_000,
				Prices:            opusPrices(),
				TTLMs:             reportTestTTL(),
				HistoricalHitRate: fptr(0.4),
			}),
		})
		want := strings.Join([]string{
			"Cache prefix: invalidated: tools (last round hit rate 40.0%)",
			"Cache warming: no warm, expected savings below the floor",
			"  Prompt 100,000 tokens, cache lifetime 5m, session remaining unknown (one refresh window assumed)",
			"  Refresh 1 x $0.0500 = $0.0500; a miss costs $0.5750 more",
			"  Continuation 15.0%, hit rate 40.0%, savings -$0.0155 against a $0.0500 floor",
		}, "\n")
		if got := strings.Join(lines, "\n"); got != want {
			t.Errorf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("renders one line when the trade cannot be priced", func(t *testing.T) {
		lines := CacheWarmingReportLines(CacheWarmingReportInput{
			PromptTokens: 0,
			Decision: EvaluateCacheWarming(CacheWarmingCandidate{
				PromptTokens: 0,
				Prices:       opusPrices(),
				TTLMs:        reportTestTTL(),
			}),
		})
		if len(lines) != 1 || lines[0] != "Cache warming: no warm, the prompt size is unknown" {
			t.Errorf("lines = %q", lines)
		}
	})

	t.Run("renders a provider without a price table", func(t *testing.T) {
		lines := CacheWarmingReportLines(CacheWarmingReportInput{
			PromptTokens: 50_000,
			TTLMs:        nil,
			Decision: EvaluateCacheWarming(CacheWarmingCandidate{
				PromptTokens: 50_000,
				Prices:       nil,
				TTLMs:        nil,
			}),
		})
		if len(lines) != 1 || lines[0] != "Cache warming: no warm, no cache price table covers this model" {
			t.Errorf("lines = %q", lines)
		}
	})
}
