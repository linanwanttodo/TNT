// Package providers 存放 llm-info 各模型提供商的内置模型目录。
// 用途：按提供商提供模型上下文窗口/输出上限/regex 等静态元数据。
// 来源：packages/llm-info/src/providers/azure.ts
package providers

// Azure 提供商的模型目录。
var Azure = ModelProvider{
	ID:              "azure",
	DisplayName:     "Azure",
	ExtraParameters: []Parameter{},
	Models: []LlmInfo{
		{
			Model:          "gpt-4o",
			DisplayName:    "GPT-4o",
			ContextLength:  128000,
			RecommendedFor: []UseCase{UseCaseChat},
		},
		{
			Model:          "gpt-4o-mini",
			DisplayName:    "GPT-4o Mini",
			ContextLength:  128000,
			RecommendedFor: []UseCase{UseCaseChat},
		},
	},
}
