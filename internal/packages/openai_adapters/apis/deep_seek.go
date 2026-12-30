// 本文件：DeepSeek 适配器（OpenAI 兼容 + beta FIM 端点）。
// 来源：packages/openai-adapters/src/apis/DeepSeek.ts
package apis

import (
	"context"
	"net/http"
	"strings"
)

// DeepSeekAPIBase 是 DeepSeek 默认基地址。
const DeepSeekAPIBase = "https://api.deepseek.com/"

// DeepSeekApi 复用 OpenAI 适配器，FIM 走 beta/completions。
type DeepSeekApi struct {
	*OpenAIApi
}

// NewDeepSeekApi 构造 DeepSeek 适配器。
func NewDeepSeekApi(config LlmConfig) *DeepSeekApi {
	if config.APIBase == "" {
		config.APIBase = DeepSeekAPIBase
	}
	config.Provider = "openai"
	return &DeepSeekApi{OpenAIApi: NewOpenAIApi(config)}
}

// FimStream 调用 beta/completions 并流式读取 SSE 的 choices[0].text。
func (a *DeepSeekApi) FimStream(ctx context.Context, body FimCreateParamsStreaming) Stream[ChatCompletionChunk] {
	endpoint := strings.TrimRight(a.APIBase, "/") + "/beta/completions"
	payload := map[string]any{
		"model":       body.Model,
		"prompt":      body.Prompt,
		"suffix":      body.Suffix,
		"max_tokens":  body.MaxTokens,
		"temperature": body.Temperature,
		"top_p":       body.TopP,
		"stop":        body.Stop,
		"stream":      true,
	}
	headers := map[string]string{
		"Content-Type":  "application/json",
		"Accept":        "application/json",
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
			chunk := ChatChunk(ChatChunkOptions{
				Content:      contentString(choice["text"]),
				FinishReason: FinishReasonFromProvider(stringValue(choice["finish_reason"]), false),
				Model:        body.Model,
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

// List 未实现。
func (a *DeepSeekApi) List(ctx context.Context) ([]Model, error) {
	return nil, errNotImplemented
}
