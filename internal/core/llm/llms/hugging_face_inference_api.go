// 文件用途：Hugging Face Inference API 文本生成 provider（SSE 流式 token）。
// 来源：core/llm/llms/HuggingFaceInferenceAPI.ts
package llms

import (
	"context"
	"errors"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
)

// HuggingFaceInferenceAPI 是 Hugging Face Inference API provider。
type HuggingFaceInferenceAPI struct {
	llm.BaseLLM
}

// NewHuggingFaceInferenceAPI 构造 Hugging Face Inference API provider。
func NewHuggingFaceInferenceAPI(options llm.LLMOptions) *HuggingFaceInferenceAPI {
	h := &HuggingFaceInferenceAPI{BaseLLM: llm.NewBaseLLM("huggingface-inference-api", options)}
	h.StreamCompleteHook = h.streamComplete
	return h
}

func (h *HuggingFaceInferenceAPI) convertArgs(options core.CompletionOptions) map[string]any {
	maxNewTokens := 1024
	if options.MaxTokens != nil {
		maxNewTokens = *options.MaxTokens
	}
	args := map[string]any{"max_new_tokens": maxNewTokens}
	setPointer(args, "temperature", options.Temperature)
	setPointer(args, "top_k", options.TopK)
	setPointer(args, "top_p", options.TopP)
	return args
}

func (h *HuggingFaceInferenceAPI) streamComplete(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) (core.PromptLog, error) {
	if h.APIBase == "" {
		return core.PromptLog{}, errors.New("No API base URL provided. Please add the `apiBase` field in your config.json.")
	}
	headers := map[string]string{
		"Authorization": "Bearer " + h.APIKey,
		"Content-Type":  "application/json",
		"Accept":        "application/json",
	}
	body := map[string]any{
		"inputs":     prompt,
		"stream":     true,
		"parameters": h.convertArgs(options),
	}
	resp, err := h.Fetch(ctx, "POST", h.APIBase, encodeJSON(body), headers)
	if err != nil {
		return core.PromptLog{}, err
	}
	defer resp.Body.Close()
	err = streamSSEJSON(resp.Body, func(chunk map[string]any) error {
		text := ""
		if token, ok := chunk["token"].(map[string]any); ok {
			text = str(token["text"])
		}
		if strings.HasSuffix(text, "</s>") {
			text = text[:len(text)-5]
		}
		return emit(text)
	})
	return core.PromptLog{}, err
}
