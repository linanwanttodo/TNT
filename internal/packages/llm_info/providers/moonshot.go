// Package providers 存放 llm-info 各模型提供商的内置模型目录。
// 用途：按提供商提供模型上下文窗口/输出上限/regex 等静态元数据。
// 来源：packages/llm-info/src/providers/moonshot.ts
package providers

import (
	"regexp"
)

// Moonshot 提供商的模型目录。
var Moonshot = ModelProvider{
	ID:          "moonshot",
	DisplayName: "Moonshot",
	Models: []LlmInfo{
		{
			Model:          "kimi-k2.5",
			DisplayName:    "Kimi K2.5",
			ContextLength:  200000,
			Regex:          regexp.MustCompile(`(?i)^kimi-k2\.5$`),
			RecommendedFor: []UseCase{UseCaseChat},
		},
	},
}
