// 文件用途：Tensorix provider，OpenAI 兼容壳。
// 来源：core/llm/llms/Tensorix.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

// Tensorix 是 tensorix provider 实例。
type Tensorix struct {
	*OpenAI
}

// NewTensorix 创建 Tensorix 实例。
func NewTensorix(options core.LLMOptions) *Tensorix {
	defaults := core.LLMOptions{
		APIBase:                      "https://api.tensorix.ai/v1/",
		Model:                        "deepseek/deepseek-chat-v3.1",
		UseLegacyCompletionsEndpoint: false,
	}
	o := NewOpenAIWithDefaults("tensorix", defaults, options)
	return &Tensorix{OpenAI: o}
}
