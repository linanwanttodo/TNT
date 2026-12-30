// Package providers 存放 llm-info 各模型提供商的内置模型目录。
// 用途：vLLM 提供商的模型目录。
// 来源：packages/llm-info/src/providers/vllm.ts
package providers

// Vllm 是本地 vLLM 提供商；与 Ollama 共用 OsLlms。
var Vllm = ModelProvider{
	ID:          "vllm",
	DisplayName: "vLLM",
	Models:      OsLlms,
}
