// Package providers 存放 llm-info 各模型提供商的内置模型目录。
// 用途：Ollama 提供商的模型目录。
// 来源：packages/llm-info/src/providers/ollama.ts
package providers

// Ollama 是本地 Ollama 提供商；与 vLLM 共用 OsLlms。
var Ollama = ModelProvider{
	ID:          "ollama",
	DisplayName: "Ollama",
	Models:      OsLlms,
}
