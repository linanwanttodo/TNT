// Package providers 存放 llm-info 各模型提供商的内置模型目录。
// 用途：按提供商提供模型上下文窗口/输出上限/regex 等静态元数据。
// 来源：packages/llm-info/src/providers/deepseek.ts
package providers

import (
	"regexp"
)

// DeepSeek 提供商的模型目录。
var DeepSeek = ModelProvider{
	ID:          "deepseek",
	DisplayName: "DeepSeek",
	Models: []LlmInfo{
		{
			Model:               "deepseek-chat",
			DisplayName:         "DeepSeek Chat",
			ContextLength:       1000000,
			MaxCompletionTokens: 393216,
			Regex:               regexp.MustCompile(`(?i)^deepseek-chat$`),
			RecommendedFor:      []UseCase{UseCaseChat},
		},
		{
			Model:               "deepseek-reasoner",
			DisplayName:         "DeepSeek Reasoner",
			ContextLength:       1000000,
			MaxCompletionTokens: 393216,
			Regex:               regexp.MustCompile(`(?i)^deepseek-reasoner$`),
			RecommendedFor:      []UseCase{UseCaseChat},
		},
	},
}
