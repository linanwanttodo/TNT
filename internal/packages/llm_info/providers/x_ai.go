// Package providers 存放 llm-info 各模型提供商的内置模型目录。
// 用途：按提供商提供模型上下文窗口/输出上限/regex 等静态元数据。
// 来源：packages/llm-info/src/providers/xAI.ts
package providers

import (
	"regexp"
)

// xAI 提供商的模型目录。
var XAI = ModelProvider{
	ID:          "xAI",
	DisplayName: "xAI",
	Models: []LlmInfo{
		{
			Model:          "grok-beta",
			DisplayName:    "Grok Beta",
			ContextLength:  128000,
			RecommendedFor: []UseCase{UseCaseChat},
			Regex:          regexp.MustCompile(`grok-beta`),
		},
		{
			Model:          "grok-2",
			DisplayName:    "Grok 2",
			ContextLength:  131072,
			RecommendedFor: []UseCase{UseCaseChat},
			Regex:          regexp.MustCompile(`grok-2`),
		},
		{
			Model:               "grok-3-mini",
			DisplayName:         "Grok 3 Mini",
			ContextLength:       131072,
			MaxCompletionTokens: 8000,
			RecommendedFor:      []UseCase{UseCaseChat},
			Regex:               regexp.MustCompile(`grok-3-mini`),
		},
		{
			Model:          "grok-3",
			DisplayName:    "Grok 3",
			ContextLength:  131072,
			RecommendedFor: []UseCase{UseCaseChat},
			Regex:          regexp.MustCompile(`^grok-3$`),
		},
		{
			Model:               "grok-3-fast",
			DisplayName:         "Grok 3 Fast",
			ContextLength:       131072,
			MaxCompletionTokens: 8192,
			RecommendedFor:      []UseCase{UseCaseChat},
			Regex:               regexp.MustCompile(`grok-3-fast`),
		},
		{
			Model:               "grok-4-fast",
			DisplayName:         "Grok 4 Fast",
			ContextLength:       2000000,
			MaxCompletionTokens: 30000,
			RecommendedFor:      []UseCase{UseCaseChat},
			Regex:               regexp.MustCompile(`^grok-4-fast$`),
		},
		{
			Model:               "grok-4-fast-reasoning",
			DisplayName:         "Grok 4 Fast Reasoning",
			ContextLength:       2000000,
			MaxCompletionTokens: 30000,
			RecommendedFor:      []UseCase{UseCaseChat},
			Regex:               regexp.MustCompile(`grok-4-fast-reasoning`),
		},
		{
			Model:               "grok-4-fast-non-reasoning",
			DisplayName:         "Grok 4 Fast Non-Reasoning",
			ContextLength:       2000000,
			MaxCompletionTokens: 30000,
			RecommendedFor:      []UseCase{UseCaseChat},
			Regex:               regexp.MustCompile(`grok-4-fast-non-reasoning`),
		},
		{
			Model:          "grok-4",
			DisplayName:    "Grok 4 Fast",
			ContextLength:  256000,
			RecommendedFor: []UseCase{UseCaseChat},
			Regex:          regexp.MustCompile(`^grok-4$`),
		},
		{
			Model:               "grok-4-1-fast",
			DisplayName:         "Grok 4.1 Fast",
			ContextLength:       2000000,
			MaxCompletionTokens: 30000,
			RecommendedFor:      []UseCase{UseCaseChat},
			Regex:               regexp.MustCompile(`^grok-4-1-fast$`),
		},
		{
			Model:          "grok-4-1-fast-reasoning",
			DisplayName:    "Grok 4.1 Fast Reasoning",
			ContextLength:  256000,
			RecommendedFor: []UseCase{UseCaseChat},
			Regex:          regexp.MustCompile(`grok-4-1-fast-reasoning`),
		},
		{
			Model:          "grok-4-1-fast-non-reasoning",
			DisplayName:    "Grok 4.1 Fast Non Reasoning",
			ContextLength:  256000,
			RecommendedFor: []UseCase{UseCaseChat},
			Regex:          regexp.MustCompile(`grok-4-1-fast-non-reasoning`),
		},
		{
			Model:               "grok-code-fast-1",
			DisplayName:         "Grok Code Fast 1",
			ContextLength:       256000,
			MaxCompletionTokens: 10000,
			RecommendedFor:      []UseCase{UseCaseChat},
			Regex:               regexp.MustCompile(`grok-code-fast-1`),
		},
	},
}
