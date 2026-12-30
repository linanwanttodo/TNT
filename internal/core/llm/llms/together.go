// 文件用途：Together AI provider，OpenAI 兼容，含模型短名映射，补全走旧式 /completions。
// 来源：core/llm/llms/Together.ts
package llms

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
)

var togetherModelIDs = map[string]string{
	"codellama-7b":        "togethercomputer/CodeLlama-7b-Instruct",
	"codellama-13b":       "togethercomputer/CodeLlama-13b-Instruct",
	"codellama-34b":       "togethercomputer/CodeLlama-34b-Instruct",
	"codellama-70b":       "codellama/CodeLlama-70b-Instruct-hf",
	"llama3-8b":           "meta-llama/Llama-3-8b-chat-hf",
	"llama3-70b":          "meta-llama/Llama-3-70b-chat-hf",
	"llama3.1-8b":         "meta-llama/Meta-Llama-3.1-8B-Instruct-Turbo",
	"llama3.1-70b":        "meta-llama/Meta-Llama-3.1-70B-Instruct-Turbo",
	"llama3.1-405b":       "meta-llama/Meta-Llama-3.1-405B-Instruct-Turbo",
	"llama3.2-3b":         "meta-llama/Llama-3.2-3B-Instruct-Turbo",
	"llama3.2-11b":        "meta-llama/Llama-3.2-11B-Vision-Instruct-Turbo",
	"llama3.2-90b":        "meta-llama/Llama-3.2-90B-Vision-Instruct-Turbo",
	"llama2-7b":           "togethercomputer/llama-2-7b-chat",
	"llama2-13b":          "togethercomputer/llama-2-13b-chat",
	"llama2-70b":          "togethercomputer/llama-2-70b-chat",
	"mistral-7b":          "mistralai/Mistral-7B-Instruct-v0.1",
	"mistral-8x7b":        "mistralai/Mixtral-8x7B-Instruct-v0.1",
	"phind-codellama-34b": "Phind/Phind-CodeLlama-34B-v2",
	"wizardcoder-34b":     "WizardLM/WizardCoder-Python-34B-V1.0",
}

// Together 是 together provider 实例。
type Together struct {
	*OpenAI
}

// NewTogether 创建 Together 实例。
func NewTogether(options core.LLMOptions) *Together {
	defaults := core.LLMOptions{APIBase: "https://api.together.xyz/v1/"}
	o := NewOpenAIWithDefaults("together", defaults, options)
	o.ConvertModelNameFn = func(model string) string {
		if converted, ok := togetherModelIDs[model]; ok {
			return converted
		}
		return o.Model
	}
	// _streamComplete 走旧的 /completions。
	o.streamCompleteHook = func(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) error {
		return o.legacyStreamComplete(ctx, prompt, options, emit)
	}
	return &Together{OpenAI: o}
}
