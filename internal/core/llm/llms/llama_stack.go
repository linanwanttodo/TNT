// 文件用途：Llama Stack provider（OpenAI 子类，支持 FIM 且 FIM 走本地 /completions）。
// 来源：core/llm/llms/LlamaStack.ts
package llms

import (
	"context"
	"net/url"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm/templates"
)

// NewLlamaStack 构造 Llama Stack provider。
func NewLlamaStack(options core.LLMOptions) *OpenAI {
	defaults := core.LLMOptions{
		APIBase: "http://localhost:8321/v1/openai/v1/",
		Model:   "meta-llama/Llama-4-Maverick-17B-128E-Instruct-FP8",
		PromptTemplates: map[string]core.PromptTemplate{
			"edit": templates.OsModelsEditPrompt,
		},
		UseLegacyCompletionsEndpoint: false,
		MaxStopWords:                 16,
	}
	o := NewOpenAIWithDefaults("llamastack", defaults, options)
	o.SupportsFimFn = func(*OpenAI) bool { return true }
	o.StreamFimFn = func(self *OpenAI, ctx context.Context, prefix, suffix string, opts core.CompletionOptions, emit func(string) error) error {
		base, err := url.Parse(self.APIBase)
		if err != nil {
			return err
		}
		endpoint := base.ResolveReference(&url.URL{Path: strings.TrimSuffix(base.Path, "/") + "/completions"}).String()
		headers := map[string]string{
			"Content-Type":  "application/json",
			"Accept":        "application/json",
			"Authorization": "Bearer " + self.APIKey,
		}
		body := map[string]any{
			"model":             opts.Model,
			"prompt":            prefix,
			"suffix":            suffix,
			"max_tokens":        opts.MaxTokens,
			"temperature":       opts.Temperature,
			"top_p":             opts.TopP,
			"frequency_penalty": opts.FrequencyPenalty,
			"presence_penalty":  opts.PresencePenalty,
			"stop":              opts.Stop,
			"stream":            true,
		}
		resp, err := fetchWithClient(ctx, self.HTTPClient, "POST", endpoint, encodeJSON(body), headers)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		return streamSSEJSON(resp.Body, func(chunk map[string]any) error {
			choices, _ := chunk["choices"].([]any)
			if len(choices) == 0 {
				return nil
			}
			choice, _ := choices[0].(map[string]any)
			return emit(str(choice["text"]))
		})
	}
	return o
}
