// 按模型价格表计算一次请求的花费，并生成可读的费用明细。
//
// 来源：core/util/calculateRequestCost.ts
package util

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// CostBreakdown 是总花费与逐项明细文本。
type CostBreakdown struct {
	Cost      float64
	Breakdown string
}

type modelPricing struct {
	Input      float64
	Output     float64
	CacheWrite float64
	CacheRead  float64
}

// anthropicPricing 按每百万 token（MTok）定价，key 为模型家族前缀。
var anthropicPricing = map[string]modelPricing{
	"claude-sonnet-4-6": {Input: 3, Output: 15, CacheWrite: 3.75, CacheRead: 0.3},
	"claude-opus-4-6":   {Input: 5, Output: 25, CacheWrite: 6.25, CacheRead: 0.5},
	"claude-opus-4-5":   {Input: 5, Output: 25, CacheWrite: 6.25, CacheRead: 0.5},
	"claude-3-opus":     {Input: 15, Output: 75, CacheWrite: 18.75, CacheRead: 1.5},
	"claude-3-5-sonnet": {Input: 3, Output: 15, CacheWrite: 3.75, CacheRead: 0.3},
	"claude-3-5-haiku":  {Input: 0.8, Output: 4, CacheWrite: 1, CacheRead: 0.08},
	"claude-3-haiku":    {Input: 0.25, Output: 1.25, CacheWrite: 0.3, CacheRead: 0.03},
}

// openAIPricing 只含输入/输出单价（每百万 token）。
var openAIPricing = map[string]modelPricing{
	"gpt-4o-mini":        {Input: 0.15, Output: 0.6},
	"gpt-4o":             {Input: 2.5, Output: 10},
	"gpt-4-turbo":        {Input: 10, Output: 30},
	"gpt-3.5-turbo-0125": {Input: 0.5, Output: 1.5},
	"gpt-3.5-turbo-1106": {Input: 1, Output: 2},
	"gpt-3.5-turbo":      {Input: 1.5, Output: 2},
	"gpt-4":              {Input: 30, Output: 60},
}

var (
	anthropicPrefixes = sortedPrefixes(anthropicPricing)
	openAIPrefixes    = sortedPrefixes(openAIPricing)
)

// sortedPrefixes 按长度降序排列前缀，保证最长匹配优先。
func sortedPrefixes(pricing map[string]modelPricing) []string {
	keys := make([]string, 0, len(pricing))
	for key := range pricing {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	return keys
}

func matchPricing(model string, pricing map[string]modelPricing, prefixes []string) *modelPricing {
	normalized := strings.ToLower(model)
	for _, prefix := range prefixes {
		if strings.HasPrefix(normalized, prefix) {
			entry := pricing[prefix]
			return &entry
		}
	}
	return nil
}

// TokenPrices 是单个模型的每百万 token 价格（含缓存读写差价）。
type TokenPrices struct {
	Input      float64
	Output     float64
	CacheWrite float64
	CacheRead  float64
}

// ModelTokenPrices 返回模型的价格表项；未知模型或提供方返回 nil。
// 只有表里同时给出缓存读写价的提供方才有答案，猜差价等于编造决定。
func ModelTokenPrices(provider, model string) *TokenPrices {
	if prices := configuredModelPrices(model); prices != nil {
		return prices
	}
	if prices := modelsDevModelPrices(model); prices != nil {
		return prices
	}
	if strings.ToLower(provider) != "anthropic" {
		return nil
	}
	entry := matchPricing(model, anthropicPricing, anthropicPrefixes)
	if entry == nil {
		return nil
	}
	return &TokenPrices{
		Input:      entry.Input,
		Output:     entry.Output,
		CacheWrite: entry.CacheWrite,
		CacheRead:  entry.CacheRead,
	}
}

// CacheReadDiscountRatio 返回缓存读取价占输入价的比例（上限 1）；未知模型返回 nil。
func CacheReadDiscountRatio(model string) *float64 {
	prices := configuredModelPrices(model)
	if prices == nil {
		prices = modelsDevModelPrices(model)
	}
	if prices != nil {
		if prices.Input <= 0 {
			return nil
		}
		ratio := prices.CacheRead / prices.Input
		if ratio > 1 {
			ratio = 1
		}
		return &ratio
	}
	entry := matchPricing(model, anthropicPricing, anthropicPrefixes)
	if entry == nil || entry.Input <= 0 {
		return nil
	}
	ratio := entry.CacheRead / entry.Input
	if ratio > 1 {
		ratio = 1
	}
	return &ratio
}

func formatNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// formatTokenCount 复刻 JS 的 toLocaleString()（千分位逗号）。
func formatTokenCount(tokens int) string {
	digits := strconv.Itoa(tokens)
	negative := strings.HasPrefix(digits, "-")
	if negative {
		digits = digits[1:]
	}
	var b strings.Builder
	if negative {
		b.WriteByte('-')
	}
	for i, ch := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	return b.String()
}

func calculateAnthropicCost(model string, usage core.Usage) *CostBreakdown {
	pricing := matchPricing(model, anthropicPricing, anthropicPrefixes)
	if pricing == nil {
		return nil
	}

	inputCost := (float64(usage.PromptTokens) / 1_000_000) * pricing.Input
	outputCost := (float64(usage.CompletionTokens) / 1_000_000) * pricing.Output

	var parts []string
	if usage.PromptTokens > 0 {
		parts = append(parts, fmt.Sprintf(
			"Input: %s tokens × $%s/MTok = $%.6f",
			formatTokenCount(usage.PromptTokens), formatNumber(pricing.Input), inputCost,
		))
	}
	if usage.CompletionTokens > 0 {
		parts = append(parts, fmt.Sprintf(
			"Output: %s tokens × $%s/MTok = $%.6f",
			formatTokenCount(usage.CompletionTokens), formatNumber(pricing.Output), outputCost,
		))
	}

	cacheCost := 0.0
	if details := usage.PromptTokensDetails; details != nil {
		if details.CacheWriteTokens > 0 {
			cacheWriteCost := (float64(details.CacheWriteTokens) / 1_000_000) * pricing.CacheWrite
			cacheCost += cacheWriteCost
			parts = append(parts, fmt.Sprintf(
				"Cache Write: %s tokens × $%s/MTok = $%.6f",
				formatTokenCount(details.CacheWriteTokens), formatNumber(pricing.CacheWrite), cacheWriteCost,
			))
		}
		if details.CachedTokens > 0 {
			cacheReadCost := (float64(details.CachedTokens) / 1_000_000) * pricing.CacheRead
			cacheCost += cacheReadCost
			parts = append(parts, fmt.Sprintf(
				"Cache Read: %s tokens × $%s/MTok = $%.6f",
				formatTokenCount(details.CachedTokens), formatNumber(pricing.CacheRead), cacheReadCost,
			))
		}
	}

	totalCost := inputCost + outputCost + cacheCost
	breakdown := "Model: " + model + "\n" + strings.Join(parts, "\n")
	if len(parts) > 1 {
		breakdown += fmt.Sprintf("\nTotal: $%.6f", totalCost)
	}
	return &CostBreakdown{Cost: totalCost, Breakdown: breakdown}
}

func calculateOpenAICost(model string, usage core.Usage) *CostBreakdown {
	pricing := matchPricing(model, openAIPricing, openAIPrefixes)
	if pricing == nil {
		return nil
	}

	inputCost := (float64(usage.PromptTokens) / 1_000_000) * pricing.Input
	outputCost := (float64(usage.CompletionTokens) / 1_000_000) * pricing.Output

	var parts []string
	if usage.PromptTokens > 0 {
		parts = append(parts, fmt.Sprintf(
			"Input: %s tokens × $%s/MTok = $%.6f",
			formatTokenCount(usage.PromptTokens), formatNumber(pricing.Input), inputCost,
		))
	}
	if usage.CompletionTokens > 0 {
		parts = append(parts, fmt.Sprintf(
			"Output: %s tokens × $%s/MTok = $%.6f",
			formatTokenCount(usage.CompletionTokens), formatNumber(pricing.Output), outputCost,
		))
	}

	totalCost := inputCost + outputCost
	breakdown := "Model: " + model + "\n" + strings.Join(parts, "\n")
	if len(parts) > 1 {
		breakdown += fmt.Sprintf("\nTotal: $%.6f", totalCost)
	}
	return &CostBreakdown{Cost: totalCost, Breakdown: breakdown}
}

// CalculateRequestCost 按提供方与模型价格计算请求花费；未知提供方/模型返回 nil。
func CalculateRequestCost(provider, model string, usage core.Usage) *CostBreakdown {
	if prices := configuredModelPrices(model); prices != nil {
		return calculatePricedCost(model, usage, prices)
	}
	if prices := modelsDevModelPrices(model); prices != nil {
		return calculatePricedCost(model, usage, prices)
	}
	switch strings.ToLower(provider) {
	case "anthropic":
		return calculateAnthropicCost(model, usage)
	case "openai":
		return calculateOpenAICost(model, usage)
	default:
		return nil
	}
}

// ModelPricingProvider 是宿主注入的用户自定义单价来源（模型配置里的 pricing）。
var ModelPricingProvider func(model string) *TokenPrices

func configuredModelPrices(model string) *TokenPrices {
	if ModelPricingProvider == nil {
		return nil
	}
	return ModelPricingProvider(model)
}

// modelsDevModelPrices 从内嵌的 models.dev 价目表里按模型 id 查价格。
func modelsDevModelPrices(model string) *TokenPrices {
	key := strings.ToLower(strings.TrimSpace(model))
	if key == "" {
		return nil
	}
	if entry, ok := modelsDevPricing[key]; ok {
		return &entry
	}
	if index := strings.LastIndex(key, "/"); index >= 0 {
		if entry, ok := modelsDevPricing[key[index+1:]]; ok {
			return &entry
		}
	}
	best := ""
	var found TokenPrices
	for id, entry := range modelsDevPricing {
		if strings.HasPrefix(key, id) && len(id) > len(best) {
			best = id
			found = entry
		}
	}
	if best == "" {
		return nil
	}
	return &found
}

func calculatePricedCost(model string, usage core.Usage, pricing *TokenPrices) *CostBreakdown {
	inputCost := (float64(usage.PromptTokens) / 1_000_000) * pricing.Input
	outputCost := (float64(usage.CompletionTokens) / 1_000_000) * pricing.Output
	var parts []string
	if usage.PromptTokens > 0 {
		parts = append(parts, fmt.Sprintf("Input: %s tokens × $%s/MTok = $%.6f", formatTokenCount(usage.PromptTokens), formatNumber(pricing.Input), inputCost))
	}
	if usage.CompletionTokens > 0 {
		parts = append(parts, fmt.Sprintf("Output: %s tokens × $%s/MTok = $%.6f", formatTokenCount(usage.CompletionTokens), formatNumber(pricing.Output), outputCost))
	}
	cacheCost := 0.0
	if details := usage.PromptTokensDetails; details != nil {
		if details.CacheWriteTokens > 0 {
			cacheWriteCost := (float64(details.CacheWriteTokens) / 1_000_000) * pricing.CacheWrite
			cacheCost += cacheWriteCost
			parts = append(parts, fmt.Sprintf("Cache Write: %s tokens × $%s/MTok = $%.6f", formatTokenCount(details.CacheWriteTokens), formatNumber(pricing.CacheWrite), cacheWriteCost))
		}
		if details.CachedTokens > 0 {
			cacheReadCost := (float64(details.CachedTokens) / 1_000_000) * pricing.CacheRead
			cacheCost += cacheReadCost
			parts = append(parts, fmt.Sprintf("Cache Read: %s tokens × $%s/MTok = $%.6f", formatTokenCount(details.CachedTokens), formatNumber(pricing.CacheRead), cacheReadCost))
		}
	}
	totalCost := inputCost + outputCost + cacheCost
	breakdown := "Model: " + model + "\n" + strings.Join(parts, "\n")
	if len(parts) > 1 {
		breakdown += fmt.Sprintf("\nTotal: $%.6f", totalCost)
	}
	return &CostBreakdown{Cost: totalCost, Breakdown: breakdown}
}
