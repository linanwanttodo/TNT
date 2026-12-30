// Package providers 存放 llm-info 各模型提供商的内置模型目录。
// 用途：按提供商提供模型上下文窗口/输出上限/regex 等静态元数据。
// 来源：packages/llm-info/src/providers/voyage.ts
package providers

// Voyage 提供商的模型目录（嵌入/重排）。
var Voyage = ModelProvider{
	ID:          "voyage",
	DisplayName: "Voyage",
	Models: []LlmInfo{
		{
			Model:         "voyage-code-2",
			DisplayName:   "Voyage Code 2",
			ContextLength: 8096,
		},
		{
			Model:          "voyage-code-3",
			DisplayName:    "Voyage Code 3",
			ContextLength:  8096,
			RecommendedFor: []UseCase{UseCaseEmbed},
		},
		{
			Model:          "rerank-2",
			DisplayName:    "Rerank 2",
			ContextLength:  8096,
			RecommendedFor: []UseCase{UseCaseRerank},
		},
		{
			Model:         "rerank-2-lite",
			DisplayName:   "Rerank 2 Lite",
			ContextLength: 8096,
		},
		{
			Model:         "rerank-lite-1",
			DisplayName:   "Rerank Lite 1",
			ContextLength: 8096,
		},
	},
}
