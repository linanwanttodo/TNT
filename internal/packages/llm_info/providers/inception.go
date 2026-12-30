// Package providers 存放 llm-info 各模型提供商的内置模型目录。
// 用途：按提供商提供模型上下文窗口/输出上限/regex 等静态元数据。
// 来源：packages/llm-info/src/providers/inception.ts
package providers

import (
	"regexp"
)

// Inception Labs 提供商的模型目录。
var Inception = ModelProvider{
	ID:          "inception",
	DisplayName: "Inception Labs",
	Models: []LlmInfo{
		{
			Model:          "mercury-2",
			DisplayName:    "Mercury 2",
			ContextLength:  128000,
			Description:    "Inception Labs' fastest reasoning diffusion model and their most powerful model, with tool calling and structured outputs support.",
			Regex:          regexp.MustCompile(`(?i)mercury-2`),
			RecommendedFor: []UseCase{UseCaseChat},
		},
		{
			Model:          "mercury-edit-2",
			DisplayName:    "Mercury Edit 2",
			ContextLength:  32000,
			Description:    "Inception Labs' code editing model for autocomplete, apply edit, and next edit suggestions.",
			Regex:          regexp.MustCompile(`(?i)mercury-edit-2`),
			RecommendedFor: []UseCase{UseCaseAutocomplete},
		},
		{
			Model:         "mercury-coder-small",
			DisplayName:   "Mercury Coder Small",
			ContextLength: 32000,
			Regex:         regexp.MustCompile(`(?i)mercury-coder-small`),
		},
	},
}
