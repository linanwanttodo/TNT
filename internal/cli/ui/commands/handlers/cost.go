// /cost 处理器：输出上下文占用、缓存命中率、输出 token 与费用；
// 以及上一轮提示缓存的表现与保持缓存温热的预期节省（只定价与展示，不发请求）。
//
// 来源：extensions/cli/src/ui/commands/handlers/cost.ts
package handlers

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	clicache "github.com/linanwanttodo/TNT/internal/cli/cache"
	"github.com/linanwanttodo/TNT/internal/cli/services"
	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core/cache"
	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func costPercent(ratio float64) string {
	clamped := math.Min(100, math.Max(0, ratio))
	return fmt.Sprintf("%.1f%%", clamped*100)
}

// costTokens 以千分位逗号格式化整数 token 数（对应 TS 的 tokens()）。
func costTokens(value float64) string {
	digits := strconv.FormatInt(int64(math.Round(value)), 10)
	negative := strings.HasPrefix(digits, "-")
	if negative {
		digits = digits[1:]
	}
	var builder strings.Builder
	for i, r := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			builder.WriteByte(',')
		}
		builder.WriteRune(r)
	}
	if negative {
		return "-" + builder.String()
	}
	return builder.String()
}

// cacheReportLines 描述上一轮提示缓存的命中与温热决策；没有提示词时返回空。
func cacheReportLines() []string {
	key := cache.CurrentPromptCacheKey()
	promptTokens := 0
	if round := cache.RecallCacheRound(key); round != nil {
		promptTokens = round.InputTokens
	}
	if promptTokens <= 0 {
		return nil
	}
	var provider string
	modelID := ""
	if services.Services.Model != nil {
		if state := services.Services.Model.GetState(); state.Model != nil {
			provider = state.Model.Provider
			modelID = state.Model.Model
		}
	}
	var providerPtr *string
	if provider != "" {
		providerPtr = &provider
	}
	ttlMs := clicache.PromptCacheTTLMs(providerPtr)
	lastRequest := cache.GetLastRequestCacheState(key)
	var hitRate *float64
	if lastRequest != nil {
		value := lastRequest.HitRate
		hitRate = &value
	}
	var prices *util.TokenPrices
	if provider != "" {
		prices = util.ModelTokenPrices(provider, modelID)
	}
	decision := clicache.EvaluateCacheWarming(clicache.CacheWarmingCandidate{
		PromptTokens:      float64(promptTokens),
		Prices:            prices,
		TTLMs:             ttlMs,
		HistoricalHitRate: hitRate,
	})
	input := clicache.CacheWarmingReportInput{
		Decision:     decision,
		PromptTokens: float64(promptTokens),
		TTLMs:        ttlMs,
		HitRate:      hitRate,
	}
	if lastRequest != nil {
		input.PrefixState = &clicache.CacheWarmingPrefixState{
			State:   string(lastRequest.State),
			Reasons: lastRequest.Reasons,
		}
	}
	lines := []string{""}
	lines = append(lines, clicache.CacheWarmingReportLines(input)...)
	return lines
}

// HandleCost 渲染 /cost 报告。
func HandleCost() SlashCommandResult {
	usage := session.GetSessionUsage()
	lines := []string{}

	if services.Services.Model != nil {
		if model := services.Services.Model.GetState().Model; model != nil {
			limit := modelContextLimit(*model)
			// 下一次请求会重发的上下文是 provider 刚测量过的提示词（页脚读同一记录）。
			// 会话累计 prompt 是每轮累加且每轮都重复计缓存，会把占用高估一个数量级。
			contextTokens := 0
			if key := cache.CurrentPromptCacheKey(); key != nil {
				if measured := compaction.MeasuredRequestFor(*key); measured != nil {
					contextTokens = measured.PromptTokens
				}
			}
			if contextTokens > 0 {
				lines = append(lines, i18n.T("cost.context", map[string]any{
					"tokens":  uiutils.CompactTokenCount(contextTokens),
					"limit":   uiutils.CompactTokenCount(limit),
					"percent": costPercent(float64(contextTokens) / float64(limit)),
				}))
			}
		}
	}

	if split := cache.CacheSplitFromUsage(usage); split != nil {
		requests := usage.ReportedUsageRequests
		unreported := usage.UnreportedUsageRequests
		details := []string{
			i18n.T("cost.cacheRead", map[string]any{"tokens": costTokens(float64(split.ReadTokens))}),
			i18n.T("cost.cacheMiss", map[string]any{"tokens": costTokens(float64(split.MissTokens))}),
		}
		if requests > 0 {
			plural := "s"
			if requests == 1 {
				plural = ""
			}
			entry := i18n.T("cost.cacheRequests", map[string]any{
				"requests": requests,
				"plural":   plural,
			})
			if unreported > 0 {
				entry += i18n.T("cost.unreported", map[string]any{"count": unreported})
			}
			details = append(details, entry)
		}
		lines = append(lines, i18n.T("cost.cacheHit", map[string]any{
			"percent": costPercent(split.HitRate),
			"details": strings.Join(details, ", "),
		}))
	}

	lines = append(lines, i18n.T("cost.output", map[string]any{
		"tokens": uiutils.CompactTokenCount(usage.CompletionTokens),
	}))

	if usage.TotalCost > 0 {
		entry := i18n.T("cost.cost", map[string]any{"amount": uiutils.FormatCostAmount(usage.TotalCost)})
		if usage.UnpricedRequests > 0 {
			entry += i18n.T("cost.unpriced", map[string]any{"count": usage.UnpricedRequests})
		}
		lines = append(lines, entry)
	}

	if usage.Compaction != nil {
		lines = append(lines, i18n.T("cost.compaction", map[string]any{
			"requests": usage.Compaction.Requests,
			"cost":     uiutils.FormatCostAmount(usage.Compaction.Cost),
		}))
	}

	if len(lines) == 0 {
		return SlashCommandResult{Output: i18n.T("cost.none", nil), OpenReport: true, ReportTitle: "Cost"}
	}
	lines = append(lines, cacheReportLines()...)
	return SlashCommandResult{Output: strings.Join(lines, "\n"), OpenReport: true, ReportTitle: "Cost"}
}
