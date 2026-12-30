// 一轮请求的调试事实（浏览器开发者面板的每轮记录）：用量、缓存拆分、首 token 时间与内容分布。
//
// 来源：core/stream/debugRoundFact.ts
package stream

import (
	"github.com/linanwanttodo/TNT/internal/core/cache"
)

// DebugUsage 是调试记录里的用量。
type DebugUsage struct {
	InputTokens            int  `json:"inputTokens,omitempty"`
	OutputTokens           int  `json:"outputTokens,omitempty"`
	TotalTokens            int  `json:"totalTokens,omitempty"`
	ReasoningTokens        *int `json:"reasoningTokens,omitempty"`
	CachedInputTokens      int  `json:"cachedInputTokens,omitempty"`
	CachedWriteInputTokens int  `json:"cachedWriteInputTokens,omitempty"`
}

// DebugRoundFact 是一轮请求的调试事实。
type DebugRoundFact struct {
	Usage                DebugUsage       `json:"usage"`
	HitRate              *float64         `json:"hitRate"`
	GenerationDurationMs *int64           `json:"generationDurationMs"`
	TokensPerSecond      *float64         `json:"tokensPerSecond"`
	AgentType            *string          `json:"agentType,omitempty"`
	IsCompacting         bool             `json:"isCompacting,omitempty"`
	Sections             *ContentSections `json:"sections,omitempty"`
}

// RecordDebugRoundHook 把一轮调试事实写入调试环（core/telemetry/debugRings.ts）。
// shortcut: core/telemetry/debugRings（batch 09）未落盘，默认空实现；落盘后由它接管。
var RecordDebugRoundHook = func(key *string, round DebugRoundFact) {}

// CalculateOutputTps 计算输出 token/秒；未知或非正值返回 nil。
// 用时是首输出到请求结束，不能用请求总耗时替代。
func CalculateOutputTps(outputTokens *int, generationDurationMs *int64) *float64 {
	if outputTokens == nil || *outputTokens < 0 || generationDurationMs == nil || *generationDurationMs <= 0 {
		return nil
	}
	tps := float64(*outputTokens) * 1000 / float64(*generationDurationMs)
	return &tps
}

// RecordDebugRoundFactOptions 是 RecordDebugRoundFact 的入参。
type RecordDebugRoundFactOptions struct {
	PromptCacheKey    *string
	InputTokens       int
	OutputTokens      int
	FullUsage         any
	CacheRead         int
	CacheWrite        int
	RequestStartTime  int64
	ResponseEndTime   int64
	FirstTokenTime    *int64
	AgentType         *string
	IsCompacting      *bool
	ContentSections   *ContentSections
	PromptCacheKeySet bool
}

func usageNumber(fullUsage any, key string) (int, bool) {
	switch usageValue := fullUsage.(type) {
	case map[string]any:
		return numberFromAny(usageValue[key])
	}
	return 0, false
}

func numberFromAny(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	}
	return 0, false
}

// RecordDebugRoundFact 记录一轮调试事实（用量、缓存拆分与首 token 时间都已在手）。
func RecordDebugRoundFact(options RecordDebugRoundFactOptions) {
	split := cache.CacheSplitFromUsage(options.FullUsage)
	reportedInput := options.InputTokens
	if split != nil {
		reportedInput = split.TotalTokens
	} else if promptTokens, ok := usageNumber(options.FullUsage, "prompt_tokens"); ok {
		reportedInput = promptTokens
	}
	reportedOutput := options.OutputTokens
	if completionTokens, ok := usageNumber(options.FullUsage, "completion_tokens"); ok {
		reportedOutput = completionTokens
	}
	reportedTotal := reportedInput + reportedOutput
	if totalTokens, ok := usageNumber(options.FullUsage, "total_tokens"); ok {
		reportedTotal = totalTokens
	}
	var reasoningTokens *int
	if details, ok := options.FullUsage.(map[string]any); ok {
		if completionDetails, ok := details["completion_tokens_details"].(map[string]any); ok {
			if value, ok := numberFromAny(completionDetails["reasoning_tokens"]); ok {
				reasoningTokens = &value
			}
		}
	}
	var generationDurationMs *int64
	if options.FirstTokenTime != nil {
		duration := options.ResponseEndTime - *options.FirstTokenTime
		if duration < 0 {
			duration = 0
		}
		generationDurationMs = &duration
	}
	var hitRate *float64
	if split != nil {
		rate := split.HitRate
		hitRate = &rate
	}
	usage := DebugUsage{
		InputTokens:     reportedInput,
		OutputTokens:    reportedOutput,
		TotalTokens:     reportedTotal,
		ReasoningTokens: reasoningTokens,
	}
	if options.CacheRead > 0 {
		usage.CachedInputTokens = options.CacheRead
	}
	if options.CacheWrite > 0 {
		usage.CachedWriteInputTokens = options.CacheWrite
	}
	isCompacting := options.IsCompacting != nil && *options.IsCompacting
	fact := DebugRoundFact{
		Usage:                usage,
		HitRate:              hitRate,
		GenerationDurationMs: generationDurationMs,
		TokensPerSecond:      CalculateOutputTps(&reportedOutput, generationDurationMs),
		AgentType:            options.AgentType,
		IsCompacting:         isCompacting,
		Sections:             options.ContentSections,
	}
	if RecordDebugRoundHook != nil {
		RecordDebugRoundHook(options.PromptCacheKey, fact)
	}
}
