// 缓存预热是否值得花钱：刷新会重读整段提示词的缓存并再买一个缓存寿命，
// 只有当它挡下的未命中比刷新费用更贵时才划算。这里只做这笔账的算术——
// 不发请求、不读全局状态，真值表可以直接测试，数字也能在行动前展示给用户。
//
// 来源：extensions/cli/src/cache/cacheWarmingDecision.ts
package cache

import (
	"math"
	"strings"

	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// DEFAULT_PROMPT_CACHE_TTL_MS 是 Anthropic 形态提示缓存默认寿命（5 分钟）：
// TNT 只写 ephemeral 断点、不申请更长留存，刷新后拿回的就是这个寿命。
const DEFAULT_PROMPT_CACHE_TTL_MS = 5 * 60_000

// MIN_WARMABLE_TTL_MS 是可预热的最短寿命：低于它的刷新会发得太晚、到达时已过期。
const MIN_WARMABLE_TTL_MS = 10_000

// MIN_EXPECTED_SAVINGS 是发出刷新所需的最低预计节省（美元）；低于它记账不抵额外请求。
const MIN_EXPECTED_SAVINGS = 0.05

// REFRESH_AT_TTL_RATIO 是刷新时点占寿命的比例（留出余量）。
const REFRESH_AT_TTL_RATIO = 0.9

// DEFAULT_CONTINUATION_PROBABILITY 是调用方没有更好数据时的续用概率：
// 跑任务的 agent 说话密集，闲置会话大多不会，取保守值。
const DEFAULT_CONTINUATION_PROBABILITY = 0.15

// CacheWarmingReason 是判定结果的成因。
type CacheWarmingReason string

const (
	CacheWarmingWorthWarming             CacheWarmingReason = "worth-warming"
	CacheWarmingSavingsBelowThreshold    CacheWarmingReason = "savings-below-threshold"
	CacheWarmingSessionEndsBeforeExpiry  CacheWarmingReason = "session-ends-before-expiry"
	CacheWarmingNoCacheSpread            CacheWarmingReason = "no-cache-spread"
	CacheWarmingPromptUnknown            CacheWarmingReason = "prompt-unknown"
	CacheWarmingPricesUnavailable        CacheWarmingReason = "prices-unavailable"
	CacheWarmingCacheLifetimeUnavailable CacheWarmingReason = "cache-lifetime-unavailable"
	CacheWarmingCacheLifetimeTooShort    CacheWarmingReason = "cache-lifetime-too-short"
)

// CacheWarmingCandidate 是一次判定的输入。
type CacheWarmingCandidate struct {
	// PromptTokens 是刷新要重发的提示词大小（provider 上报值，0 表示未知）。
	PromptTokens float64
	// Prices 是模型单价表；nil 表示没有覆盖该模型的表。
	Prices *coreutil.TokenPrices
	// TTLMs 是上次请求写入的缓存条目寿命；nil/0 表示未知。
	TTLMs *float64
	// RemainingSessionMs 是调用方估计的会话剩余时间；nil 表示未知。
	RemainingSessionMs *float64
	// HistoricalHitRate 是近几轮从缓存读取的占比 0..1。
	HistoricalHitRate *float64
	// ContinuationProbability 是一个缓存寿命内有真实请求到达的概率 0..1。
	ContinuationProbability *float64
}

// CacheWarmingDecision 是判定结果。
type CacheWarmingDecision struct {
	Action             string             `json:"action"` // "warm" | "stop"
	Reason             CacheWarmingReason `json:"reason"`
	EconomicsAvailable bool               `json:"economicsAvailable"`
	// WarmCostPerRefresh 是一次刷新的价格：提示词的缓存读取价外加一个输出 token。
	WarmCostPerRefresh float64 `json:"warmCostPerRefresh"`
	// WarmCostTotal 是会话剩余时间内所有刷新的价格。
	WarmCostTotal float64 `json:"warmCostTotal"`
	// MissCost 是缓存条目消失后一次真实请求多付的价格。
	MissCost                float64 `json:"missCost"`
	ContinuationProbability float64 `json:"continuationProbability"`
	// RefreshCount 是剩余会话需要的刷新次数；时间未知时为 1。
	RefreshCount int `json:"refreshCount"`
	// ExpectedSavings 是折后避免的未命中减去刷新账单（美元）。
	ExpectedSavings float64 `json:"expectedSavings"`
}

// CacheRefreshIntervalMs 返回一个缓存寿命内的刷新间隔；寿命太短留不出余量时返回 nil。
// 刷新在寿命的九成处发出，且绝不晚于过期前 10 秒。
func CacheRefreshIntervalMs(ttlMs float64) *float64 {
	if math.IsNaN(ttlMs) || math.IsInf(ttlMs, 0) || ttlMs <= MIN_WARMABLE_TTL_MS {
		return nil
	}
	interval := math.Floor(math.Min(ttlMs*REFRESH_AT_TTL_RATIO, ttlMs-MIN_WARMABLE_TTL_MS))
	if interval < 1 {
		interval = 1
	}
	return &interval
}

// PromptCacheTTLMs 返回 TNT 发送 ephemeral 断点的提供方的缓存寿命；
// 自动缓存的提供方没有可延长的寿命，返回 nil。
func PromptCacheTTLMs(provider *string) *float64 {
	value := ""
	if provider != nil {
		value = strings.ToLower(*provider)
	}
	switch value {
	case "anthropic", "bedrock":
		ttl := float64(DEFAULT_PROMPT_CACHE_TTL_MS)
		return &ttl
	default:
		return nil
	}
}

func warmingAmount(value *float64) *float64 {
	if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) || *value < 0 {
		return nil
	}
	return value
}

func warmingRatio(value *float64) *float64 {
	if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) {
		return nil
	}
	clamped := math.Min(1, math.Max(0, *value))
	return &clamped
}

func warmingUnavailable(reason CacheWarmingReason) CacheWarmingDecision {
	return CacheWarmingDecision{
		Action:             "stop",
		Reason:             reason,
		EconomicsAvailable: false,
	}
}

// EvaluateCacheWarming 为一次对话定价“预热还是停止”。
// 任何无法定价的分支都以各自原因停止，而不是拿猜测去花真钱。
func EvaluateCacheWarming(candidate CacheWarmingCandidate) CacheWarmingDecision {
	promptTokensValue := candidate.PromptTokens
	promptTokens := warmingAmount(&promptTokensValue)
	if promptTokens == nil || *promptTokens <= 0 {
		return warmingUnavailable(CacheWarmingPromptUnknown)
	}

	prices := candidate.Prices
	if prices == nil {
		return warmingUnavailable(CacheWarmingPricesUnavailable)
	}
	input := warmingAmount(&prices.Input)
	output := warmingAmount(&prices.Output)
	cacheWrite := warmingAmount(&prices.CacheWrite)
	cacheRead := warmingAmount(&prices.CacheRead)
	if input == nil || output == nil || cacheWrite == nil || cacheRead == nil {
		return warmingUnavailable(CacheWarmingPricesUnavailable)
	}
	if *input == 0 && *output == 0 && *cacheWrite == 0 && *cacheRead == 0 {
		return warmingUnavailable(CacheWarmingPricesUnavailable)
	}

	ttlMs := warmingAmount(candidate.TTLMs)
	if ttlMs == nil || *ttlMs == 0 {
		return warmingUnavailable(CacheWarmingCacheLifetimeUnavailable)
	}
	intervalMs := CacheRefreshIntervalMs(*ttlMs)
	if intervalMs == nil {
		return warmingUnavailable(CacheWarmingCacheLifetimeTooShort)
	}

	// 写入缓存不收费的提供方，未命中按普通输入价计费；收费的则按写入价重付。
	missPricePerMTok := *input
	if *cacheWrite > 0 {
		missPricePerMTok = *cacheWrite
	}
	missCost := math.Max(0, (missPricePerMTok-*cacheRead)*(*promptTokens)) / 1_000_000
	warmCostPerRefresh := ((*cacheRead)*(*promptTokens) + *output) / 1_000_000
	probability := DEFAULT_CONTINUATION_PROBABILITY
	if clamped := warmingRatio(candidate.ContinuationProbability); clamped != nil {
		probability = *clamped
	}
	// 未知的历史按“前缀一直被读取”处理：未命中代价已经计入了丢缓存的损失，
	// 只有测到的下降才该打折。
	hitRate := 1.0
	if clamped := warmingRatio(candidate.HistoricalHitRate); clamped != nil {
		hitRate = *clamped
	}

	remaining := warmingAmount(candidate.RemainingSessionMs)
	endsFirst := remaining != nil && *remaining <= *ttlMs
	refreshCount := 1
	if endsFirst {
		refreshCount = 0
	} else if remaining != nil {
		refreshCount = int(math.Ceil(*remaining / *intervalMs))
		if refreshCount < 1 {
			refreshCount = 1
		}
	}

	warmCostTotal := warmCostPerRefresh * float64(refreshCount)
	expectedSavings := -warmCostTotal
	if missCost > 0 {
		expectedSavings = probability*hitRate*missCost*float64(refreshCount) - warmCostTotal
	}
	priced := CacheWarmingDecision{
		Action:                  "stop",
		Reason:                  CacheWarmingSavingsBelowThreshold,
		EconomicsAvailable:      true,
		WarmCostPerRefresh:      warmCostPerRefresh,
		WarmCostTotal:           warmCostTotal,
		MissCost:                missCost,
		ContinuationProbability: probability,
		RefreshCount:            refreshCount,
		ExpectedSavings:         expectedSavings,
	}

	// 价差为零或负说明读缓存和重写一样贵，刷新只会增加开销。
	if missCost <= 0 {
		priced.Reason = CacheWarmingNoCacheSpread
		return priced
	}
	if endsFirst {
		priced.Reason = CacheWarmingSessionEndsBeforeExpiry
		priced.ExpectedSavings = 0
		return priced
	}
	if expectedSavings < MIN_EXPECTED_SAVINGS {
		return priced
	}
	priced.Action = "warm"
	priced.Reason = CacheWarmingWorthWarming
	return priced
}
