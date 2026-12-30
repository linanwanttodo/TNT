// 文件用途：Lemonade 本地 provider（OpenAI 兼容；无 openai-adapters 适配器，故不走委托）。
// 来源：core/llm/llms/Lemonade.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

// NewLemonade 构造 Lemonade provider。
func NewLemonade(options core.LLMOptions) *OpenAI {
	defaults := core.LLMOptions{
		APIBase: "http://localhost:8000/api/v1/",
	}
	o := NewOpenAIWithDefaults("lemonade", defaults, options)
	o.UseOpenAIAdapterFor = []string{}
	return o
}
