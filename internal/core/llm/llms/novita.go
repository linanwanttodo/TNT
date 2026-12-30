// 文件用途：Novita provider，OpenAI 兼容，文本补全走旧式 /completions 端点。
// 来源：core/llm/llms/Novita.ts
package llms

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
)

var novitaModelIDs = map[string]string{
	"deepseek-r1":   "deepseek/deepseek-r1",
	"deepseek_v3":   "deepseek/deepseek_v3",
	"llama3-8b":     "meta-llama/llama-3-8b-instruct",
	"llama3-70b":    "meta-llama/llama-3-70b-instruct",
	"llama3.1-8b":   "meta-llama/llama-3.1-8b-instruct",
	"llama3.1-70b":  "meta-llama/llama-3.1-70b-instruct",
	"llama3.1-405b": "meta-llama/llama-3.1-405b-instruct",
	"llama3.2-1b":   "meta-llama/llama-3.2-1b-instruct",
	"llama3.2-3b":   "meta-llama/llama-3.2-3b-instruct",
	"llama3.2-11b":  "meta-llama/llama-3.2-11b-vision-instruct",
	"llama3.3-70b":  "meta-llama/llama-3.3-70b-instruct",
	"mistral-nemo":  "mistralai/mistral-nemo",
	"mistral-7b":    "mistralai/mistral-7b-instruct",
}

// Novita 是 novita provider 实例。
type Novita struct {
	*OpenAI
}

// NewNovita 创建 Novita 实例。
func NewNovita(options core.LLMOptions) *Novita {
	defaults := core.LLMOptions{APIBase: "https://api.novita.ai/v3/openai/"}
	o := NewOpenAIWithDefaults("novita", defaults, options)
	o.ConvertModelNameFn = func(model string) string {
		if converted, ok := novitaModelIDs[model]; ok {
			return converted
		}
		return o.Model
	}
	// _streamComplete 走旧的 /completions。
	o.streamCompleteHook = func(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) error {
		return o.legacyStreamComplete(ctx, prompt, options, emit)
	}
	return &Novita{OpenAI: o}
}
