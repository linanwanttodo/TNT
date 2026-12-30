// Package providers 存放 llm-info 各模型提供商的内置模型目录。
// 用途：按提供商提供模型上下文窗口/输出上限/regex 等静态元数据。
// 来源：packages/llm-info/src/providers/bedrock.ts
package providers

// Bedrock 提供商的模型目录。
var Bedrock = ModelProvider{
	ID:          "bedrock",
	DisplayName: "Bedrock",
	Models: []LlmInfo{
		{
			Model:               "anthropic.claude-sonnet-4-5-20250929-v1:0",
			DisplayName:         "Claude Sonnet 4.5",
			ContextLength:       200000,
			MaxCompletionTokens: 64000,
		},
		{
			Model:               "anthropic.claude-opus-4-6-v1",
			DisplayName:         "Claude Opus 4.6",
			ContextLength:       1000000,
			MaxCompletionTokens: 128000,
		},
		{
			Model:               "anthropic.claude-haiku-4-5-20251001-v1:0",
			DisplayName:         "Claude Haiku 4.5",
			ContextLength:       200000,
			MaxCompletionTokens: 64000,
		},
		{
			Model:               "amazon.nova-pro-v1:0",
			DisplayName:         "Amazon Nova Pro",
			ContextLength:       300000,
			MaxCompletionTokens: 8192,
		},
		{
			Model:               "amazon.nova-lite-v1:0",
			DisplayName:         "Amazon Nova Lite",
			ContextLength:       300000,
			MaxCompletionTokens: 8192,
		},
		{
			Model:               "amazon.nova-micro-v1:0",
			DisplayName:         "Amazon Nova Micro",
			ContextLength:       128000,
			MaxCompletionTokens: 8192,
		},
		{
			Model:               "meta.llama4-maverick-17b-instruct-v1:0",
			DisplayName:         "Llama 4 Maverick 17B",
			ContextLength:       1000000,
			MaxCompletionTokens: 16384,
		},
		{
			Model:               "deepseek.r1-v1:0",
			DisplayName:         "DeepSeek R1",
			ContextLength:       128000,
			MaxCompletionTokens: 32768,
		},
		{
			Model:               "deepseek.v3-v1:0",
			DisplayName:         "DeepSeek V3",
			ContextLength:       163840,
			MaxCompletionTokens: 81920,
		},
		{
			Model:               "deepseek.v3.2-v1:0",
			DisplayName:         "DeepSeek V3.2",
			ContextLength:       163840,
			MaxCompletionTokens: 81920,
		},
	},
}
