// /cost 命令测试：缓存拆分、测量上下文占比、缓存预热报告与本地化输出。
//
// 来源：extensions/cli/src/ui/commands/handlers/cost.test.ts
package handlers

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/cache"
	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

const costTestKey = "cost-test-key"

func setupCostTest(t *testing.T) {
	t.Helper()
	previousKey := cache.CurrentHostedPromptCacheKey
	cache.CurrentHostedPromptCacheKey = func() string { return costTestKey }
	// 同包其它用例会改全局默认上下文窗口，这里显式钉回产品默认 200k。
	utils.SetModelCapabilityDefaults(utils.ModelCapabilityDefaults{})
	t.Cleanup(func() { utils.SetModelCapabilityDefaults(utils.ModelCapabilityDefaults{}) })
	previousModelState := services.Services.Model.CurrentState()
	services.Services.Model.SetCurrentState(coreservices.ModelServiceState{
		Model: &config.ModelConfig{Provider: "anthropic", Model: "claude-opus-4-6"},
	})
	session.GetSessionManager().SetSession(core.Session{
		SessionID: "cost-session",
		Usage: &core.SessionUsage{
			Usage: core.Usage{
				PromptTokens:     123549,
				CompletionTokens: 2377,
				PromptTokensDetails: &core.PromptTokensDetail{
					CachedTokens:     98560,
					CacheWriteTokens: 0,
				},
			},
			TotalCost:             0.5,
			ReportedUsageRequests: 12,
		},
	})
	t.Cleanup(func() {
		key := costTestKey
		cache.ForgetCacheRound(&key)
		cache.ForgetLastRequestCacheState(&key)
		compaction.ClearMeasuredRequests()
		cache.CurrentHostedPromptCacheKey = previousKey
		services.Services.Model.SetCurrentState(previousModelState)
	})
}

func TestHandleCost(t *testing.T) {
	t.Run("leaves the cache section out before any round reported a prompt", func(t *testing.T) {
		setupCostTest(t)
		if strings.Contains(HandleCost().Output, "Cache warming") {
			t.Fatal("unexpected cache warming section")
		}
	})

	t.Run("reports the session cache split at the provider's rate with its counts", func(t *testing.T) {
		setupCostTest(t)
		output := HandleCost().Output
		if !strings.Contains(output, "Cache hit: 79.8% (read 98,560, miss 24,989, 12 requests)") {
			t.Fatalf("unexpected cache line: %q", output)
		}
		if !strings.Contains(output, "Output: 2.4k tokens (session)") {
			t.Fatalf("unexpected output line: %q", output)
		}
	})

	t.Run("shows the measured context share, not the cumulative prompt sum", func(t *testing.T) {
		setupCostTest(t)
		compaction.RecordMeasuredRequest(costTestKey, compaction.MeasuredRequest{
			PromptTokens:  20345,
			HistoryLength: 1,
			PrefixKey:     costTestKey,
		})
		output := HandleCost().Output
		if !strings.Contains(output, "Context: 20.3k / 200k (10.2%)") {
			t.Fatalf("unexpected context line: %q", output)
		}
		if strings.Contains(output, "61.0%") {
			t.Fatalf("should not show cumulative percentage: %q", output)
		}
	})

	t.Run("prices the last round's prompt against the model's cache table", func(t *testing.T) {
		setupCostTest(t)
		key := costTestKey
		cache.RecordCacheRound(&key, cache.CacheRound{InputTokens: 90000, CacheReadTokens: 83000})
		cache.RememberLastRequestCacheState(cache.LastRequestCacheState{
			State:   cache.CachePrefixFull,
			Reasons: []string{},
			HitRate: 0.92,
		}, &key)
		output := HandleCost().Output
		for _, want := range []string{
			"Cache warming: no warm, expected savings below the floor",
			"Cache prefix: full (last round hit rate 92.0%)",
			"Prompt 90,000 tokens, cache lifetime 5m",
			"a miss costs $0.5175 more",
		} {
			if !strings.Contains(output, want) {
				t.Fatalf("output missing %q: %q", want, output)
			}
		}
	})

	t.Run("renders the spend and cache report in the active locale", func(t *testing.T) {
		setupCostTest(t)
		previous := i18n.GetLocale()
		t.Cleanup(func() { i18n.SetLocale(previous) })
		i18n.SetLocale(i18n.LocaleZhCN)
		key := costTestKey
		compaction.RecordMeasuredRequest(costTestKey, compaction.MeasuredRequest{
			PromptTokens:  20345,
			HistoryLength: 1,
			PrefixKey:     costTestKey,
		})
		cache.RecordCacheRound(&key, cache.CacheRound{InputTokens: 90000, CacheReadTokens: 83000})
		cache.RememberLastRequestCacheState(cache.LastRequestCacheState{
			State:   cache.CachePrefixFull,
			Reasons: []string{},
			HitRate: 0.92,
		}, &key)
		output := HandleCost().Output
		for _, want := range []string{
			"上下文：", "缓存命中：", "输出：", "费用：$0.50", "缓存预热：", "缓存前缀：full",
		} {
			if !strings.Contains(output, want) {
				t.Fatalf("output missing %q: %q", want, output)
			}
		}
	})
}
