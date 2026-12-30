// 文件用途：llama.cpp server provider（SSE 流式 /completion）。
// 来源：core/llm/llms/LlamaCpp.ts
package llms

import (
	"context"
	"net/url"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
)

// LlamaCpp 是 llama.cpp server provider。
type LlamaCpp struct {
	llm.BaseLLM
}

// NewLlamaCpp 构造 llama.cpp provider。
func NewLlamaCpp(options llm.LLMOptions) *LlamaCpp {
	return newLlamaCppFamily("llama.cpp", options)
}

// newLlamaCppFamily 供 LlamaCpp 与 Llamafile 共用实现，仅 provider 名不同。
func newLlamaCppFamily(providerName string, options llm.LLMOptions) *LlamaCpp {
	if options.APIBase == "" {
		options.APIBase = "http://127.0.0.1:8080/"
	}
	l := &LlamaCpp{BaseLLM: llm.NewBaseLLM(providerName, options)}
	l.StreamCompleteHook = l.streamComplete
	return l
}

func (l *LlamaCpp) convertArgs(options core.CompletionOptions, _ string) map[string]any {
	args := map[string]any{}
	setPointer(args, "n_predict", options.MaxTokens)
	setPointer(args, "frequency_penalty", options.FrequencyPenalty)
	setPointer(args, "presence_penalty", options.PresencePenalty)
	setPointer(args, "min_p", options.MinP)
	setPointer(args, "mirostat", options.Mirostat)
	setSlice(args, "stop", options.Stop)
	setPointer(args, "top_k", options.TopK)
	setPointer(args, "top_p", options.TopP)
	setPointer(args, "temperature", options.Temperature)
	return args
}

func (l *LlamaCpp) streamComplete(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) (core.PromptLog, error) {
	headers := map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + l.APIKey,
	}
	if l.RequestOptions != nil {
		headers = mergeHeaders(headers, l.RequestOptions.Headers)
	}
	base, err := url.Parse(ensureTrailingSlash(l.APIBase))
	if err != nil {
		return core.PromptLog{}, err
	}
	endpoint := base.ResolveReference(&url.URL{Path: "completion"}).String()
	body := map[string]any{
		"model":  l.Model,
		"prompt": prompt,
		"stream": true,
	}
	for k, v := range l.convertArgs(options, prompt) {
		body[k] = v
	}
	resp, err := l.Fetch(ctx, "POST", endpoint, encodeJSON(body), headers)
	if err != nil {
		return core.PromptLog{}, err
	}
	defer resp.Body.Close()
	err = streamSSEJSON(resp.Body, func(value map[string]any) error {
		if content, ok := value["content"].(string); ok && content != "" {
			return emit(content)
		}
		return nil
	})
	return core.PromptLog{}, err
}
