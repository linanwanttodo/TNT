// 文件用途：MiMo（小米）provider（OpenAI 兼容；无 openai-adapters 适配器，故不走委托）。
// 来源：core/llm/llms/Mimo.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

// NewMimo 构造 MiMo provider。
func NewMimo(options core.LLMOptions) *OpenAI {
	defaults := core.LLMOptions{
		APIBase: "https://api.xiaomimimo.com/v1/",
		Model:   "mimo-v2-flash",
	}
	o := NewOpenAIWithDefaults("mimo", defaults, options)
	o.UseOpenAIAdapterFor = []string{}
	return o
}
