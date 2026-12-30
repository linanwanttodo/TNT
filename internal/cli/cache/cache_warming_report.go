// 花费报告里的缓存段落：上一轮前缀发生了什么，以及保持缓存预热预计能省多少。
// 这里只报告，不改变行为：不发请求，让判定模块的数字能在真实会话里对照着读。
//
// 来源：extensions/cli/src/cache/cacheWarmingReport.ts
package cache

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// CacheWarmingReportInput 是生成缓存报告段落的输入。
type CacheWarmingReportInput struct {
	Decision     CacheWarmingDecision
	PromptTokens float64
	TTLMs        *float64
	// HitRate 是上一轮已完成请求的命中率（provider 上报值）。
	HitRate            *float64
	RemainingSessionMs *float64
	// PrefixState 是上一轮请求对前缀的状态判定。
	PrefixState *CacheWarmingPrefixState
}

// CacheWarmingPrefixState 是上一轮请求的前缀状态与原因。
type CacheWarmingPrefixState struct {
	State   string
	Reasons []string
}

// warmingReasonText 把判定原因映射到文案 key。
var warmingReasonText = map[CacheWarmingReason]string{
	CacheWarmingWorthWarming:             "cache.reason.worthWarming",
	CacheWarmingSavingsBelowThreshold:    "cache.reason.savingsBelowThreshold",
	CacheWarmingSessionEndsBeforeExpiry:  "cache.reason.sessionEndsBeforeExpiry",
	CacheWarmingNoCacheSpread:            "cache.reason.noCacheSpread",
	CacheWarmingPromptUnknown:            "cache.reason.promptUnknown",
	CacheWarmingPricesUnavailable:        "cache.reason.pricesUnavailable",
	CacheWarmingCacheLifetimeUnavailable: "cache.reason.cacheLifetimeUnavailable",
	CacheWarmingCacheLifetimeTooShort:    "cache.reason.cacheLifetimeTooShort",
}

func warmingDollars(value float64) string {
	if value < 0 {
		return fmt.Sprintf("-$%.4f", math.Abs(value))
	}
	return fmt.Sprintf("$%.4f", value)
}

// warmingTokens 按千位分组，不依赖机器 locale。
func warmingTokens(value float64) string {
	rounded := int64(math.Round(value))
	digits := strconv.FormatInt(rounded, 10)
	sign := ""
	if strings.HasPrefix(digits, "-") {
		sign = "-"
		digits = digits[1:]
	}
	length := len(digits)
	if length <= 3 {
		return sign + digits
	}
	var builder strings.Builder
	builder.WriteString(sign)
	head := length % 3
	if head > 0 {
		builder.WriteString(digits[:head])
		if length > head {
			builder.WriteString(",")
		}
	}
	for i := head; i < length; i += 3 {
		if i > head {
			builder.WriteString(",")
		}
		builder.WriteString(digits[i : i+3])
	}
	return builder.String()
}

func warmingPercent(value float64) string {
	return fmt.Sprintf("%.1f%%", value*100)
}

func warmingDuration(ms *float64) string {
	if ms == nil {
		return i18n.T("cache.unknown", nil)
	}
	minutes := *ms / 60_000
	if minutes >= 1 {
		return fmt.Sprintf("%.0fm", minutes)
	}
	return fmt.Sprintf("%.0fs", math.Round(*ms/1000))
}

// CacheWarmingReportLines 把报告渲染成行。首行总是给出结论，下面只有在能定价时才跟细节。
func CacheWarmingReportLines(input CacheWarmingReportInput) []string {
	decision := input.Decision
	var verdict string
	if decision.Action == "warm" {
		verdict = i18n.T("cache.verdictWarm", map[string]any{
			"savings": warmingDollars(decision.ExpectedSavings),
		})
	} else {
		reasonKey := warmingReasonText[decision.Reason]
		verdict = i18n.T("cache.verdictNoWarm", map[string]any{
			"reason": i18n.T(reasonKey, nil),
		})
	}
	lines := []string{}
	if input.PrefixState != nil {
		reasons := ""
		if len(input.PrefixState.Reasons) > 0 {
			reasons = i18n.T("cache.prefixReasons", map[string]any{
				"reasons": strings.Join(input.PrefixState.Reasons, ", "),
			})
		}
		rate := ""
		if input.HitRate != nil {
			rate = i18n.T("cache.hitRate", map[string]any{
				"rate": warmingPercent(*input.HitRate),
			})
		}
		lines = append(lines, i18n.T("cache.prefix", map[string]any{
			"state":   input.PrefixState.State,
			"reasons": reasons,
			"rate":    rate,
		}))
	}
	lines = append(lines, i18n.T("cache.warming", map[string]any{"verdict": verdict}))

	if !decision.EconomicsAvailable {
		return lines
	}

	remaining := i18n.T("cache.remainingUnknown", nil)
	if input.RemainingSessionMs != nil {
		remaining = warmingDuration(input.RemainingSessionMs)
	}
	lines = append(lines, i18n.T("cache.promptLine", map[string]any{
		"tokens":    warmingTokens(input.PromptTokens),
		"lifetime":  warmingDuration(input.TTLMs),
		"remaining": remaining,
	}))
	if decision.RefreshCount == 0 {
		lines = append(lines, i18n.T("cache.noRefresh", map[string]any{
			"missCost": warmingDollars(decision.MissCost),
		}))
	} else {
		lines = append(lines, i18n.T("cache.refresh", map[string]any{
			"count":              decision.RefreshCount,
			"warmCostPerRefresh": warmingDollars(decision.WarmCostPerRefresh),
			"warmCostTotal":      warmingDollars(decision.WarmCostTotal),
			"missCost":           warmingDollars(decision.MissCost),
		}))
	}
	hitRate := i18n.T("cache.unknown", nil)
	if input.HitRate != nil {
		hitRate = warmingPercent(*input.HitRate)
	}
	lines = append(lines, i18n.T("cache.continuation", map[string]any{
		"continuation": warmingPercent(decision.ContinuationProbability),
		"hitRate":      hitRate,
		"savings":      warmingDollars(decision.ExpectedSavings),
		"floor":        warmingDollars(MIN_EXPECTED_SAVINGS),
	}))
	return lines
}
