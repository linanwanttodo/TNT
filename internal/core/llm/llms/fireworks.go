// 文件用途：Fireworks provider（OpenAI 子类，少量模型名映射）。
// 来源：core/llm/llms/Fireworks.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

var fireworksModelConversion = map[string]string{
	"starcoder-7b": "accounts/fireworks/models/starcoder-7b",
}

// NewFireworks 构造 Fireworks provider。
func NewFireworks(options core.LLMOptions) *OpenAI {
	defaults := core.LLMOptions{
		APIBase: "https://api.fireworks.ai/inference/v1/",
	}
	o := NewOpenAIWithDefaults("fireworks", defaults, options)
	o.ConvertModelNameFn = func(model string) string {
		if converted, ok := fireworksModelConversion[model]; ok {
			return converted
		}
		return model
	}
	return o
}
