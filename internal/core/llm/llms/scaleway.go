// 文件用途：Scaleway Generative APIs provider，OpenAI 兼容，含模型短名映射。
// 来源：core/llm/llms/Scaleway.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

var scalewayModelIDs = map[string]string{
	"llama3.1-8b":                   "llama-3.1-8b-instruct",
	"llama3.3-70b":                  "llama-3.3-70b-instruct",
	"pixtral-12b":                   "pixtral-12b-2409",
	"mistral-small3.1":              "mistral-small-3.1-24b-instruct-2503",
	"mistral-small3.2":              "mistral-small-3.2-24b-instruct-2506",
	"devstral-small":                "devstral-small-2505",
	"deepseek-r1-distill-llama-70b": "deepseek-r1-distill-llama-70b",
	"qwen2.5-coder-32b":             "qwen2.5-coder-32b-instruct",
	"qwen3-coder-30b-a3b":           "qwen3-coder-30b-a3b-instruct",
	"qwen3-235b-a22b":               "qwen3-235b-a22b-instruct-2507",
	"gemma-3-27b":                   "gemma-3-27b-it",
	"gpt-oss-120b":                  "gpt-oss-120b",
}

// Scaleway 是 scaleway provider 实例。
type Scaleway struct {
	*OpenAI
}

// NewScaleway 创建 Scaleway 实例。
func NewScaleway(options core.LLMOptions) *Scaleway {
	defaults := core.LLMOptions{
		APIBase:                      "https://api.scaleway.ai/v1/",
		Model:                        "qwen3-coder-30b-a3b-instruct",
		UseLegacyCompletionsEndpoint: false,
	}
	o := NewOpenAIWithDefaults("scaleway", defaults, options)
	o.ConvertModelNameFn = func(model string) string {
		if converted, ok := scalewayModelIDs[model]; ok {
			return converted
		}
		return o.Model
	}
	o.ConvertArgsFn = func(o *OpenAI, options core.CompletionOptions, messages []core.ChatMessage) map[string]any {
		modified := options
		modified.Model = o.ConvertModelName(options.Model)
		return o.defaultConvertArgs(modified, messages)
	}
	return &Scaleway{OpenAI: o}
}
