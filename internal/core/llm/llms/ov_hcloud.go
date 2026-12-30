// 文件用途：OVHcloud AI Endpoints provider，OpenAI 兼容，含模型短名映射。
// 来源：core/llm/llms/OVHcloud.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

var ovhcloudModelIDs = map[string]string{
	"llama3.1-8b":                   "Llama-3.1-8B-Instruct",
	"llama3.1-70b":                  "Meta-Llama-3_1-70B-Instruct",
	"llama3.3-70b":                  "Meta-Llama-3_3-70B-Instruct",
	"qwen2.5-coder-32b":             "Qwen2.5-Coder-32B-Instruct",
	"qwen3-32b":                     "Qwen3-32B",
	"qwen3-coder-30b-a3b":           "Qwen3-Coder-30B-A3B-Instruct",
	"qwen2.5-vl-72b":                "Qwen2.5-VL-72B-Instruct",
	"codestral-mamba-latest":        "mamba-codestral-7B-v0.1",
	"mistral-7b":                    "Mistral-7B-Instruct-v0.3",
	"mistral-8x7b":                  "Mixtral-8x7B-Instruct-v0.1",
	"mistral-nemo":                  "Mistral-Nemo-Instruct-2407",
	"mistral-small-3.2-24b":         "Mistral-Small-3.2-24B-Instruct-2506",
	"gpt-oss-20b":                   "gpt-oss-20b",
	"gpt-oss-120b":                  "gpt-oss-120b",
	"DeepSeek-R1-Distill-Llama-70B": "DeepSeek-R1-Distill-Llama-70B",
}

// OVHcloud 是 ovhcloud provider 实例。
type OVHcloud struct {
	*OpenAI
}

// NewOVHcloud 创建 OVHcloud 实例。
func NewOVHcloud(options core.LLMOptions) *OVHcloud {
	defaults := core.LLMOptions{
		APIBase:                      "https://oai.endpoints.kepler.ai.cloud.ovh.net/v1/",
		Model:                        "Qwen2.5-Coder-32B-Instruct",
		UseLegacyCompletionsEndpoint: false,
	}
	o := NewOpenAIWithDefaults("ovhcloud", defaults, options)
	o.ConvertModelNameFn = func(model string) string {
		if converted, ok := ovhcloudModelIDs[model]; ok {
			return converted
		}
		return o.Model
	}
	o.ConvertArgsFn = func(o *OpenAI, options core.CompletionOptions, messages []core.ChatMessage) map[string]any {
		modified := options
		modified.Model = o.ConvertModelName(options.Model)
		return o.defaultConvertArgs(modified, messages)
	}
	return &OVHcloud{OpenAI: o}
}
