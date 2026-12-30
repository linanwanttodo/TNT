// Package providers 存放 llm-info 各模型提供商的内置模型目录。
// 用途：按提供商提供模型上下文窗口/输出上限/regex 等静态元数据。
// 来源：packages/llm-info/src/providers/zai.ts
package providers

import (
	"regexp"
)

// Z.ai 提供商的模型目录。
var ZAI = ModelProvider{
	ID:          "zAI",
	DisplayName: "Z.ai",
	Models: []LlmInfo{
		{
			Model:          "glm-5",
			DisplayName:    "GLM-5",
			ContextLength:  128000,
			RecommendedFor: []UseCase{UseCaseChat},
			Regex:          regexp.MustCompile(`glm-5`),
		},
		{
			Model:          "glm-4.7",
			DisplayName:    "GLM-4.7",
			ContextLength:  128000,
			RecommendedFor: []UseCase{UseCaseChat},
			Regex:          regexp.MustCompile(`glm-4\.7`),
		},
		{
			Model:          "glm-4-plus",
			DisplayName:    "GLM-4 Plus",
			ContextLength:  128000,
			RecommendedFor: []UseCase{UseCaseChat},
			Regex:          regexp.MustCompile(`glm-4-plus`),
		},
		{
			Model:          "glm-4.5",
			DisplayName:    "GLM-4.5",
			ContextLength:  128000,
			RecommendedFor: []UseCase{UseCaseChat},
			Regex:          regexp.MustCompile(`glm-4\.5`),
		},
	},
}
