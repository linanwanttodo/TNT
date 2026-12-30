// 用量账本的 provider 标签与未知模型的回退价格表。
//
// 来源：core/stream/providerCost.ts
package stream

import "strings"

// DetectProvider 根据模型名推断粗略的 provider 标签（用量账本行用）。
func DetectProvider(modelName string) string {
	normalized := strings.ToLower(modelName)
	if strings.Contains(normalized, "gpt") || strings.Contains(normalized, "openai") {
		return "openai"
	}
	if strings.Contains(normalized, "claude") || strings.Contains(normalized, "anthropic") {
		return "anthropic"
	}
	// 未识别时按 anthropic 处理，保持向后兼容。
	return "anthropic"
}

// CalculateFallbackCost 是未知模型的简单回退计价：输入 $1/MTok，输出 $2/MTok。
func CalculateFallbackCost(inputTokens int, outputTokens int) float64 {
	return float64(inputTokens*1+outputTokens*2) / 1_000_000
}
