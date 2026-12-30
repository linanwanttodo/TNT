// 缓存预热判定的真值表测试：覆盖定价、概率、会话剩余时间与各种不可定价输入。
//
// 来源：extensions/cli/src/cache/cacheWarmingDecision.test.ts
package cache

import (
	"math"
	"testing"

	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// opusPrices 是 Claude Opus 4.6 的每百万 token 价格，直接取自 core 的价格表。
func opusPrices() *coreutil.TokenPrices {
	return &coreutil.TokenPrices{Input: 5, Output: 25, CacheWrite: 6.25, CacheRead: 0.5}
}

const testTTL = 5 * 60_000

func fptr(value float64) *float64 { return &value }

func sptr(value string) *string { return &value }

func expectCloseTo(t *testing.T, label string, got, want float64, precision int) {
	t.Helper()
	tolerance := 0.5 * math.Pow(10, -float64(precision))
	if math.IsNaN(got) || math.Abs(got-want) >= tolerance {
		t.Errorf("%s = %v, want ~%v (tolerance %v)", label, got, want, tolerance)
	}
}

func decideDefault(t *testing.T, mutate func(*CacheWarmingCandidate)) CacheWarmingDecision {
	t.Helper()
	candidate := CacheWarmingCandidate{
		PromptTokens: 100_000,
		Prices:       opusPrices(),
		TTLMs:        fptr(testTTL),
	}
	if mutate != nil {
		mutate(&candidate)
	}
	return EvaluateCacheWarming(candidate)
}

func TestCacheRefreshIntervalMs(t *testing.T) {
	if got := CacheRefreshIntervalMs(300_000); got == nil || *got != 270_000 {
		t.Fatalf("CacheRefreshIntervalMs(300000) = %v, want 270000", got)
	}
	if got := CacheRefreshIntervalMs(11_000); got == nil || *got != 1_000 {
		t.Fatalf("CacheRefreshIntervalMs(11000) = %v, want 1000", got)
	}
	for _, ttl := range []float64{MIN_WARMABLE_TTL_MS, 1_000, 0, math.NaN()} {
		if got := CacheRefreshIntervalMs(ttl); got != nil {
			t.Errorf("CacheRefreshIntervalMs(%v) = %v, want nil", ttl, *got)
		}
	}
}

func TestPromptCacheTTLMs(t *testing.T) {
	for _, provider := range []string{"anthropic", "Anthropic", "bedrock"} {
		got := PromptCacheTTLMs(sptr(provider))
		if got == nil || *got != DEFAULT_PROMPT_CACHE_TTL_MS {
			t.Errorf("PromptCacheTTLMs(%q) = %v, want %d", provider, got, DEFAULT_PROMPT_CACHE_TTL_MS)
		}
	}
	for _, provider := range []string{"openai", "gemini"} {
		if got := PromptCacheTTLMs(sptr(provider)); got != nil {
			t.Errorf("PromptCacheTTLMs(%q) = %v, want nil", provider, *got)
		}
	}
	if got := PromptCacheTTLMs(nil); got != nil {
		t.Errorf("PromptCacheTTLMs(nil) = %v, want nil", *got)
	}
}

func TestEvaluateCacheWarmingTruthTable(t *testing.T) {
	t.Run("warms a large prompt when a request is certain to follow", func(t *testing.T) {
		decision := decideDefault(t, func(c *CacheWarmingCandidate) {
			c.ContinuationProbability = fptr(1)
			c.HistoricalHitRate = fptr(0.9)
		})
		if decision.Action != "warm" || decision.Reason != CacheWarmingWorthWarming {
			t.Fatalf("action=%s reason=%s, want warm/worth-warming", decision.Action, decision.Reason)
		}
		if !decision.EconomicsAvailable {
			t.Fatal("economicsAvailable = false, want true")
		}
		expectCloseTo(t, "missCost", decision.MissCost, 0.575, 10)
		expectCloseTo(t, "warmCostPerRefresh", decision.WarmCostPerRefresh, 0.050025, 10)
		if decision.RefreshCount != 1 {
			t.Errorf("refreshCount = %d, want 1", decision.RefreshCount)
		}
		expectCloseTo(t, "expectedSavings", decision.ExpectedSavings, 0.467475, 10)
	})

	t.Run("stops the same prompt when the cadence is only the default", func(t *testing.T) {
		decision := decideDefault(t, func(c *CacheWarmingCandidate) {
			c.HistoricalHitRate = fptr(0.9)
		})
		if decision.ContinuationProbability != DEFAULT_CONTINUATION_PROBABILITY {
			t.Errorf("continuationProbability = %v, want %v", decision.ContinuationProbability, DEFAULT_CONTINUATION_PROBABILITY)
		}
		expectCloseTo(t, "expectedSavings", decision.ExpectedSavings, 0.0276, 10)
		if decision.Action != "stop" || decision.Reason != CacheWarmingSavingsBelowThreshold {
			t.Errorf("action=%s reason=%s, want stop/savings-below-threshold", decision.Action, decision.Reason)
		}
		if !decision.EconomicsAvailable {
			t.Error("economicsAvailable = false, want true")
		}
	})

	t.Run("warms a small prompt only just above the floor", func(t *testing.T) {
		decision := decideDefault(t, func(c *CacheWarmingCandidate) {
			c.PromptTokens = 10_000
			c.ContinuationProbability = fptr(1)
			c.HistoricalHitRate = fptr(1)
		})
		expectCloseTo(t, "expectedSavings", decision.ExpectedSavings, 0.052475, 10)
		if decision.ExpectedSavings <= MIN_EXPECTED_SAVINGS {
			t.Errorf("expectedSavings = %v, want > %v", decision.ExpectedSavings, MIN_EXPECTED_SAVINGS)
		}
		if decision.Action != "warm" {
			t.Errorf("action = %s, want warm", decision.Action)
		}
	})

	t.Run("stops the same small prompt one hit-rate point lower", func(t *testing.T) {
		decision := decideDefault(t, func(c *CacheWarmingCandidate) {
			c.PromptTokens = 10_000
			c.ContinuationProbability = fptr(1)
			c.HistoricalHitRate = fptr(0.95)
		})
		expectCloseTo(t, "expectedSavings", decision.ExpectedSavings, 0.0496, 10)
		if decision.Action != "stop" || decision.Reason != CacheWarmingSavingsBelowThreshold {
			t.Errorf("action=%s reason=%s, want stop/savings-below-threshold", decision.Action, decision.Reason)
		}
	})

	t.Run("scales the bill with the refreshes the remaining session needs", func(t *testing.T) {
		decision := decideDefault(t, func(c *CacheWarmingCandidate) {
			c.ContinuationProbability = fptr(1)
			c.HistoricalHitRate = fptr(0.9)
			c.RemainingSessionMs = fptr(1_500_000)
		})
		if decision.RefreshCount != 6 {
			t.Errorf("refreshCount = %d, want 6", decision.RefreshCount)
		}
		expectCloseTo(t, "warmCostTotal", decision.WarmCostTotal, 6*0.050025, 10)
		expectCloseTo(t, "expectedSavings", decision.ExpectedSavings, 6*0.467475, 10)
		if decision.Action != "warm" {
			t.Errorf("action = %s, want warm", decision.Action)
		}
	})

	t.Run("turns a marginal single refresh into a warm across a long session", func(t *testing.T) {
		short := decideDefault(t, func(c *CacheWarmingCandidate) { c.HistoricalHitRate = fptr(0.9) })
		if short.Action != "stop" {
			t.Errorf("short action = %s, want stop", short.Action)
		}
		long := decideDefault(t, func(c *CacheWarmingCandidate) {
			c.HistoricalHitRate = fptr(0.9)
			c.RemainingSessionMs = fptr(1_500_000)
		})
		if long.Action != "warm" {
			t.Errorf("long action = %s, want warm", long.Action)
		}
	})

	t.Run("stops when the session ends before the entry expires", func(t *testing.T) {
		decision := decideDefault(t, func(c *CacheWarmingCandidate) {
			c.RemainingSessionMs = fptr(200_000)
		})
		if decision.Action != "stop" || decision.Reason != CacheWarmingSessionEndsBeforeExpiry {
			t.Errorf("action=%s reason=%s, want stop/session-ends-before-expiry", decision.Action, decision.Reason)
		}
		if decision.RefreshCount != 0 || decision.WarmCostTotal != 0 || decision.ExpectedSavings != 0 {
			t.Errorf("refreshCount=%d warmCostTotal=%v expectedSavings=%v, want all zero",
				decision.RefreshCount, decision.WarmCostTotal, decision.ExpectedSavings)
		}
		expectCloseTo(t, "missCost", decision.MissCost, 0.575, 10)
		if !decision.EconomicsAvailable {
			t.Error("economicsAvailable = false, want true")
		}
	})

	t.Run("stops when the session is already over", func(t *testing.T) {
		decision := decideDefault(t, func(c *CacheWarmingCandidate) { c.RemainingSessionMs = fptr(0) })
		if decision.Reason != CacheWarmingSessionEndsBeforeExpiry {
			t.Errorf("reason = %s, want session-ends-before-expiry", decision.Reason)
		}
	})

	t.Run("prices a free cache write as a plain input miss", func(t *testing.T) {
		decision := decideDefault(t, func(c *CacheWarmingCandidate) {
			c.Prices = &coreutil.TokenPrices{Input: 2.5, Output: 10, CacheWrite: 0, CacheRead: 1.25}
			c.ContinuationProbability = fptr(1)
			c.HistoricalHitRate = fptr(1)
		})
		expectCloseTo(t, "missCost", decision.MissCost, 0.125, 10)
		expectCloseTo(t, "expectedSavings", decision.ExpectedSavings, 0.125-0.12501, 10)
		if decision.Action != "stop" {
			t.Errorf("action = %s, want stop", decision.Action)
		}
	})

	t.Run("keeps a large prompt's savings large", func(t *testing.T) {
		decision := decideDefault(t, func(c *CacheWarmingCandidate) {
			c.PromptTokens = 1_000_000
			c.ContinuationProbability = fptr(1)
			c.HistoricalHitRate = fptr(1)
		})
		expectCloseTo(t, "missCost", decision.MissCost, 5.75, 10)
		expectCloseTo(t, "expectedSavings", decision.ExpectedSavings, 5.249975, 10)
		if decision.Action != "warm" {
			t.Errorf("action = %s, want warm", decision.Action)
		}
	})
}

func TestEvaluateCacheWarmingUnpriceableInputs(t *testing.T) {
	t.Run("stops without a prompt size", func(t *testing.T) {
		for _, promptTokens := range []float64{0, -1, math.NaN(), math.Inf(1)} {
			decision := decideDefault(t, func(c *CacheWarmingCandidate) { c.PromptTokens = promptTokens })
			if decision.Action != "stop" || decision.Reason != CacheWarmingPromptUnknown {
				t.Errorf("promptTokens=%v action=%s reason=%s, want stop/prompt-unknown", promptTokens, decision.Action, decision.Reason)
			}
			if decision.EconomicsAvailable || decision.ExpectedSavings != 0 {
				t.Errorf("promptTokens=%v economicsAvailable=%v expectedSavings=%v, want false/0",
					promptTokens, decision.EconomicsAvailable, decision.ExpectedSavings)
			}
		}
	})

	t.Run("stops without a price table", func(t *testing.T) {
		decision := decideDefault(t, func(c *CacheWarmingCandidate) { c.Prices = nil })
		if decision.Reason != CacheWarmingPricesUnavailable || decision.EconomicsAvailable {
			t.Errorf("reason=%s economicsAvailable=%v, want prices-unavailable/false", decision.Reason, decision.EconomicsAvailable)
		}
	})

	t.Run("stops on a partly unreadable price row", func(t *testing.T) {
		// 说明：Go 的 TokenPrices 字段是 float64，没有 JS 的 undefined 状态；
		// “某字段缺失”由上面的 nil 价格表覆盖，这里覆盖 NaN 与负数。
		rows := []*coreutil.TokenPrices{
			{Input: math.NaN(), Output: 25, CacheWrite: 6.25, CacheRead: 0.5},
			{Input: 5, Output: -1, CacheWrite: 6.25, CacheRead: 0.5},
		}
		for _, prices := range rows {
			decision := decideDefault(t, func(c *CacheWarmingCandidate) { c.Prices = prices })
			if decision.Reason != CacheWarmingPricesUnavailable {
				t.Errorf("prices=%+v reason=%s, want prices-unavailable", prices, decision.Reason)
			}
		}
	})

	t.Run("stops on an all-zero price row", func(t *testing.T) {
		decision := decideDefault(t, func(c *CacheWarmingCandidate) {
			c.Prices = &coreutil.TokenPrices{Input: 0, Output: 0, CacheWrite: 0, CacheRead: 0}
		})
		if decision.Reason != CacheWarmingPricesUnavailable || decision.EconomicsAvailable {
			t.Errorf("reason=%s economicsAvailable=%v, want prices-unavailable/false", decision.Reason, decision.EconomicsAvailable)
		}
	})

	t.Run("stops when a miss costs no more than a read", func(t *testing.T) {
		decision := decideDefault(t, func(c *CacheWarmingCandidate) {
			c.Prices = &coreutil.TokenPrices{Input: 3, Output: 15, CacheWrite: 0, CacheRead: 3}
			c.ContinuationProbability = fptr(1)
			c.HistoricalHitRate = fptr(1)
		})
		if decision.Reason != CacheWarmingNoCacheSpread {
			t.Errorf("reason = %s, want no-cache-spread", decision.Reason)
		}
		if decision.MissCost != 0 {
			t.Errorf("missCost = %v, want 0", decision.MissCost)
		}
		expectCloseTo(t, "expectedSavings", decision.ExpectedSavings, -decision.WarmCostTotal, 10)
		if !decision.EconomicsAvailable {
			t.Error("economicsAvailable = false, want true")
		}
		if decision.Action != "stop" {
			t.Errorf("action = %s, want stop", decision.Action)
		}
	})

	t.Run("stops when the cache lifetime is unknown", func(t *testing.T) {
		cases := []*float64{nil, fptr(0), fptr(math.NaN())}
		for _, ttl := range cases {
			decision := decideDefault(t, func(c *CacheWarmingCandidate) { c.TTLMs = ttl })
			if decision.Reason != CacheWarmingCacheLifetimeUnavailable || decision.EconomicsAvailable {
				t.Errorf("ttl=%v reason=%s economicsAvailable=%v, want cache-lifetime-unavailable/false",
					ttl, decision.Reason, decision.EconomicsAvailable)
			}
		}
	})

	t.Run("stops when the lifetime is too short to refresh inside", func(t *testing.T) {
		decision := decideDefault(t, func(c *CacheWarmingCandidate) { c.TTLMs = fptr(MIN_WARMABLE_TTL_MS) })
		if decision.Reason != CacheWarmingCacheLifetimeTooShort || decision.EconomicsAvailable {
			t.Errorf("reason=%s economicsAvailable=%v, want cache-lifetime-too-short/false", decision.Reason, decision.EconomicsAvailable)
		}
	})
}

func TestEvaluateCacheWarmingProbabilityInputs(t *testing.T) {
	t.Run("treats an unknown hit rate as a prefix that keeps being read", func(t *testing.T) {
		decision := decideDefault(t, func(c *CacheWarmingCandidate) { c.ContinuationProbability = fptr(1) })
		expectCloseTo(t, "expectedSavings", decision.ExpectedSavings, 0.575-0.050025, 10)
	})

	t.Run("clamps probabilities outside zero and one", func(t *testing.T) {
		over := decideDefault(t, func(c *CacheWarmingCandidate) {
			c.ContinuationProbability = fptr(5)
			c.HistoricalHitRate = fptr(1)
		})
		one := decideDefault(t, func(c *CacheWarmingCandidate) {
			c.ContinuationProbability = fptr(1)
			c.HistoricalHitRate = fptr(1)
		})
		if over.ContinuationProbability != 1 {
			t.Errorf("over.continuationProbability = %v, want 1", over.ContinuationProbability)
		}
		expectCloseTo(t, "over.expectedSavings", over.ExpectedSavings, one.ExpectedSavings, 10)

		under := decideDefault(t, func(c *CacheWarmingCandidate) {
			c.ContinuationProbability = fptr(-1)
			c.HistoricalHitRate = fptr(1)
		})
		if under.ContinuationProbability != 0 {
			t.Errorf("under.continuationProbability = %v, want 0", under.ContinuationProbability)
		}
		expectCloseTo(t, "under.expectedSavings", under.ExpectedSavings, -under.WarmCostTotal, 10)
		if under.Action != "stop" {
			t.Errorf("under.action = %s, want stop", under.Action)
		}
	})

	t.Run("lets a zero hit rate cancel the benefit", func(t *testing.T) {
		decision := decideDefault(t, func(c *CacheWarmingCandidate) {
			c.ContinuationProbability = fptr(1)
			c.HistoricalHitRate = fptr(0)
		})
		expectCloseTo(t, "expectedSavings", decision.ExpectedSavings, -decision.WarmCostTotal, 10)
		if decision.Reason != CacheWarmingSavingsBelowThreshold {
			t.Errorf("reason = %s, want savings-below-threshold", decision.Reason)
		}
	})

	t.Run("treats an unreadable remaining time as one window", func(t *testing.T) {
		decision := decideDefault(t, func(c *CacheWarmingCandidate) {
			c.RemainingSessionMs = fptr(math.NaN())
			c.ContinuationProbability = fptr(1)
			c.HistoricalHitRate = fptr(1)
		})
		if decision.RefreshCount != 1 {
			t.Errorf("refreshCount = %d, want 1", decision.RefreshCount)
		}
	})
}
