// 本文件：Llama Stack 适配器（OpenAI 兼容，FIM 走 completions 端点）。
// 来源：packages/openai-adapters/src/apis/LlamaStack.ts
package apis

import (
	"context"
	"net/http"
	"strings"
)

const LlamastackAPIBase = "http://localhost:8321/v1/openai/v1/"

// LlamastackApi 在 OpenAI 适配器基础上覆写 FimStream。
type LlamastackApi struct {
	*OpenAIApi
}

// NewLlamastackApi 构造 Llama Stack 适配器（默认 apiKey 为 dummy）。
func NewLlamastackApi(config LlmConfig) *LlamastackApi {
	if config.APIBase == "" {
		config.APIBase = LlamastackAPIBase
	}
	if config.APIKey == "" {
		config.APIKey = "dummy"
	}
	config.Provider = "openai"
	return &LlamastackApi{OpenAIApi: NewOpenAIApi(config)}
}

// FimStream 用 completions 端点实现 FIM。
func (a *LlamastackApi) FimStream(ctx context.Context, body FimCreateParamsStreaming) Stream[ChatCompletionChunk] {
	endpoint := strings.TrimRight(a.APIBase, "/") + "/completions"
	payload := map[string]any{
		"model":                 body.Model,
		"prompt":                body.Prompt,
		"suffix":                body.Suffix,
		"max_tokens":            body.MaxTokens,
		"max_completion_tokens": body.MaxCompletionTokens,
		"temperature":           body.Temperature,
		"top_p":                 body.TopP,
		"frequency_penalty":     body.FrequencyPenalty,
		"presence_penalty":      body.PresencePenalty,
		"stop":                  body.Stop,
		"stream":                true,
	}
	headers := map[string]string{
		"Content-Type":  "application/json",
		"Accept":        "application/json",
		"x-api-key":     a.Config.APIKey,
		"Authorization": "Bearer " + a.Config.APIKey,
	}
	resp, err := doRequest(ctx, http.MethodPost, endpoint, headers, payload, a.Config.RequestOptions)
	if err != nil {
		return errorStream[ChatCompletionChunk](err)
	}
	raw := streamSSE(ctx, resp)
	out := make(chan ChatCompletionChunk)
	errCh := make(chan error, 1)
	go func() {
		defer close(out)
		var sendErr error
		for data := range raw.Ch {
			choices, _ := data["choices"].([]any)
			if len(choices) == 0 {
				continue
			}
			choice, _ := choices[0].(map[string]any)
			var text any
			if choice != nil {
				text = choice["text"]
			}
			chunk := ChatChunk(ChatChunkOptions{
				Content:      contentString(text),
				Model:        body.Model,
				FinishReason: FinishReasonFromProvider(stringValue(choice["finish_reason"]), false),
			})
			select {
			case out <- chunk:
			case <-ctx.Done():
				sendErr = ctx.Err()
			}
			if sendErr != nil {
				break
			}
		}
		if raw.Err != nil {
			if err := <-raw.Err; err != nil && sendErr == nil {
				sendErr = err
			}
		}
		errCh <- sendErr
	}()
	return Stream[ChatCompletionChunk]{Ch: out, Err: errCh}
}
