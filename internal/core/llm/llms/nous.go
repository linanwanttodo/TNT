// 文件用途：Nous provider，OpenAI 兼容；无 adapter，显式声明空委托集合。
// 来源：core/llm/llms/Nous.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

// Nous 是 nous provider 实例。
type Nous struct {
	*OpenAI
}

// NewNous 创建 Nous 实例。
func NewNous(options core.LLMOptions) *Nous {
	defaults := core.LLMOptions{
		APIBase:                      "https://inference-api.nousresearch.com/v1",
		UseLegacyCompletionsEndpoint: false,
	}
	o := NewOpenAIWithDefaults("nous", defaults, options)
	o.UseOpenAIAdapterFor = []string{}
	return &Nous{OpenAI: o}
}
