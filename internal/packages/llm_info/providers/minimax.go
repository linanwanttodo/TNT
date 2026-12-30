// Package providers 存放 llm-info 各模型提供商的内置模型目录。
// 用途：按提供商提供模型上下文窗口/输出上限/regex 等静态元数据。
// 来源：packages/llm-info/src/providers/minimax.ts
package providers

import (
	"regexp"
)

// MiniMax 提供商的模型目录。
var MiniMax = ModelProvider{
	ID:          "minimax",
	DisplayName: "MiniMax",
	Models: []LlmInfo{
		{
			Model:               "MiniMax-M2.7",
			DisplayName:         "MiniMax M2.7",
			ContextLength:       204800,
			MaxCompletionTokens: 192000,
			Description:         "Latest flagship model with enhanced reasoning and coding capabilities.",
			Regex:               regexp.MustCompile(`(?i)MiniMax-M2\.7$`),
			RecommendedFor:      []UseCase{UseCaseChat},
		},
		{
			Model:               "MiniMax-M2.7-highspeed",
			DisplayName:         "MiniMax M2.7 Highspeed",
			ContextLength:       204800,
			MaxCompletionTokens: 192000,
			Description:         "High-speed version of M2.7 for low-latency scenarios.",
			Regex:               regexp.MustCompile(`(?i)MiniMax-M2\.7-highspeed`),
			RecommendedFor:      []UseCase{UseCaseChat},
		},
		{
			Model:               "MiniMax-M2.5",
			DisplayName:         "MiniMax M2.5",
			ContextLength:       204800,
			MaxCompletionTokens: 192000,
			Description:         "Peak performance with ultimate value. Excels at complex reasoning, code generation, and multi-step tasks.",
			Regex:               regexp.MustCompile(`(?i)MiniMax-M2\.5$`),
			RecommendedFor:      []UseCase{UseCaseChat},
		},
		{
			Model:               "MiniMax-M2.5-highspeed",
			DisplayName:         "MiniMax M2.5 Highspeed",
			ContextLength:       204800,
			MaxCompletionTokens: 192000,
			Description:         "Same performance as M2.5, faster and more agile for latency-sensitive tasks.",
			Regex:               regexp.MustCompile(`(?i)MiniMax-M2\.5-highspeed`),
			RecommendedFor:      []UseCase{UseCaseChat},
		},
	},
}
