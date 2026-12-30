// 文件用途：SambaNova provider，OpenAI 兼容，含模型短名映射。
// 来源：core/llm/llms/SambaNova.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

var sambaNovaModelIDs = map[string]string{
	"llama4-maverick":               "Llama-4-Maverick-17B-128E-Instruct",
	"llama3.3-70b":                  "Meta-Llama-3.3-70B-Instruct",
	"llama3.3-swalllow-70b":         "Llama-3.3-Swallow-70B-Instruct-v0.4",
	"llama3.1-8b":                   "Meta-Llama-3.1-8B-Instruct",
	"deepseek-r1-distill-llama-70b": "DeepSeek-R1-Distill-Llama-70B",
	"deepseek-r1":                   "DeepSeek-R1",
	"deepseek-v3":                   "DeepSeek-V3-0324",
	"deepseek-v3.1":                 "DeepSeek-V3-0324",
	"gpt-oss-120b":                  "gpt-oss-120b",
	"qwen3-32b":                     "Qwen3-32B",
}

// SambaNova 是 sambanova provider 实例。
type SambaNova struct {
	*OpenAI
}

// NewSambaNova 创建 SambaNova 实例。
func NewSambaNova(options core.LLMOptions) *SambaNova {
	defaults := core.LLMOptions{APIBase: "https://api.sambanova.ai/v1/"}
	o := NewOpenAIWithDefaults("sambanova", defaults, options)
	o.ConvertModelNameFn = func(model string) string {
		if converted, ok := sambaNovaModelIDs[model]; ok {
			return converted
		}
		return o.Model
	}
	return &SambaNova{OpenAI: o}
}
