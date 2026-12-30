// Package providers 存放 llm-info 各模型提供商的内置模型目录。
// 用途：本地推理（Ollama / vLLM）共用的模型清单。
// 来源：packages/llm-info/src/providers/os.ts
package providers

// OsLlms 是本地推理共享的模型目录。
var OsLlms = []LlmInfo{
	{
		Model:         "starcoder2:3b",
		DisplayName:   "StarCoder 2 3B",
		ContextLength: 8192,
	},
}
