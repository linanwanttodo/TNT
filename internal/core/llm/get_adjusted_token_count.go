// 文件用途：按模型分词器差异对 llama/gpt 分词计数加安全系数。
// 来源：core/llm/getAdjustedTokenCount.ts
package llm

import (
	"math"
	"strings"
)

// 各模型族相对 gpt 分词器的 token 比例（含约 10% 安全缓冲）。
const (
	anthropicTokenMultiplier = 1.23
	geminiTokenMultiplier    = 1.18
	mistralTokenMultiplier   = 1.26
)

// GetAdjustedTokenCountFromModel 用基础分词计数与模型名估算实际 token 数（向上取整）。
func GetAdjustedTokenCountFromModel(baseTokens int, modelName string) int {
	multiplier := 1.0
	lowerModelName := strings.ToLower(modelName)
	switch {
	case strings.Contains(lowerModelName, "claude"):
		multiplier = anthropicTokenMultiplier
	case strings.Contains(lowerModelName, "gemini"):
		multiplier = geminiTokenMultiplier
	case strings.Contains(lowerModelName, "stral") || strings.Contains(lowerModelName, "mixtral"):
		// Mistral 家族：mistral、mixtral、codestral、devstral 等。
		multiplier = mistralTokenMultiplier
	}
	return int(math.Ceil(float64(baseTokens) * multiplier))
}
