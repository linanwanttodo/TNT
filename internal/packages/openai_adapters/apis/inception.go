// 本文件：Inception 适配器（OpenAI 兼容 + next-edit/apply 专用端点 + FIM）。
// 来源：packages/openai-adapters/src/apis/Inception.ts
package apis

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// Inception 的标记 token 与默认基地址。
const (
	UniqueToken      = "<|!@#IS_NEXT_EDIT!@#|>"
	ApplyUniqueToken = "<|!@#IS_APPLY!@#|>"
	InceptionAPIBase = "https://api.inceptionlabs.ai/v1/"
)

// InceptionApi 复用 OpenAI 适配器。
type InceptionApi struct {
	*OpenAIApi
}

// NewInceptionApi 构造 Inception 适配器。
func NewInceptionApi(config LlmConfig) *InceptionApi {
	if config.APIBase == "" {
		config.APIBase = InceptionAPIBase
	}
	config.Provider = "openai"
	return &InceptionApi{OpenAIApi: NewOpenAIApi(config)}
}

func (a *InceptionApi) inceptionHeaders() map[string]string {
	return map[string]string{
		"Content-Type":  "application/json",
		"Accept":        "application/json",
		"Authorization": "Bearer " + a.Config.APIKey,
	}
}

// ChatCompletionStream 路由 next-edit/apply 请求到专用端点，其余走普通对话。
func (a *InceptionApi) ChatCompletionStream(ctx context.Context, body ChatCompletionCreateParams) Stream[ChatCompletionChunk] {
	if isNextEdit(body.Messages) {
		body.Messages = removeMessageToken(body.Messages, UniqueToken)
		return a.streamCustomEndpoint(ctx, "edit/completions", body)
	}
	if isApply(body.Messages) {
		body.Messages = removeMessageToken(body.Messages, ApplyUniqueToken)
		return a.streamCustomEndpoint(ctx, "apply/completions", body)
	}
	return a.OpenAIApi.ChatCompletionStream(ctx, body)
}

// ChatCompletionNonStream 路由 next-edit/apply 请求到专用端点。
func (a *InceptionApi) ChatCompletionNonStream(ctx context.Context, body ChatCompletionCreateParams) (*ChatCompletion, error) {
	if isNextEdit(body.Messages) {
		body.Messages = removeMessageToken(body.Messages, UniqueToken)
		return a.nonStreamCustomEndpoint(ctx, "edit/completions", body)
	}
	if isApply(body.Messages) {
		body.Messages = removeMessageToken(body.Messages, ApplyUniqueToken)
		return a.nonStreamCustomEndpoint(ctx, "apply/completions", body)
	}
	return a.OpenAIApi.ChatCompletionNonStream(ctx, body)
}

// EditCompletionStream 走 edit/completions 的流式端点。
func (a *InceptionApi) EditCompletionStream(ctx context.Context, body ChatCompletionCreateParams) Stream[ChatCompletionChunk] {
	return a.streamCustomEndpoint(ctx, "edit/completions", body)
}

// EditCompletionNonStream 走 edit/completions 的非流式端点。
func (a *InceptionApi) EditCompletionNonStream(ctx context.Context, body ChatCompletionCreateParams) (*ChatCompletion, error) {
	return a.nonStreamCustomEndpoint(ctx, "edit/completions", body)
}

// ApplyCompletionStream 走 apply/completions 的流式端点。
func (a *InceptionApi) ApplyCompletionStream(ctx context.Context, body ChatCompletionCreateParams) Stream[ChatCompletionChunk] {
	return a.streamCustomEndpoint(ctx, "apply/completions", body)
}

// ApplyCompletionNonStream 走 apply/completions 的非流式端点。
func (a *InceptionApi) ApplyCompletionNonStream(ctx context.Context, body ChatCompletionCreateParams) (*ChatCompletion, error) {
	return a.nonStreamCustomEndpoint(ctx, "apply/completions", body)
}

// FimStream 走 completions 端点，空 suffix 用 <|endoftext|>，max_tokens 默认 150。
func (a *InceptionApi) FimStream(ctx context.Context, body FimCreateParamsStreaming) Stream[ChatCompletionChunk] {
	endpoint := strings.TrimRight(a.APIBase, "/") + "/completions"
	suffix := strings.TrimSpace(body.Suffix)
	if suffix == "" {
		suffix = "<|endoftext|>"
	}
	maxTokens := body.MaxTokens
	if maxTokens == nil {
		v := 150
		maxTokens = &v
	}
	stop := append([]string{}, stopStrings(body.Stop)...)
	stop = append(stop, "\n\n", "\n \n")
	payload := map[string]any{
		"model":             body.Model,
		"prompt":            body.Prompt,
		"suffix":            suffix,
		"max_tokens":        *maxTokens,
		"temperature":       body.Temperature,
		"top_p":             body.TopP,
		"frequency_penalty": body.FrequencyPenalty,
		"presence_penalty":  body.PresencePenalty,
		"stop":              stop,
		"stream":            true,
	}
	resp, err := doRequest(ctx, http.MethodPost, endpoint, a.inceptionHeaders(), payload, a.Config.RequestOptions)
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
			if choice == nil {
				continue
			}
			chunk := ChatChunk(ChatChunkOptions{Content: contentString(choice["text"]), Model: body.Model})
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
func (a *InceptionApi) List(ctx context.Context) ([]Model, error) {
	return nil, errNotImplemented
}

func isNextEdit(messages []ChatCompletionMessageParam) bool {
	return anyMessageEndsWith(messages, UniqueToken)
}

func isApply(messages []ChatCompletionMessageParam) bool {
	return anyMessageEndsWith(messages, ApplyUniqueToken)
}

func anyMessageEndsWith(messages []ChatCompletionMessageParam, token string) bool {
	for _, message := range messages {
		if content, ok := message.Content.(string); ok && strings.HasSuffix(content, token) {
			return true
		}
	}
	return false
}

func removeMessageToken(messages []ChatCompletionMessageParam, token string) []ChatCompletionMessageParam {
	if len(messages) == 0 {
		return messages
	}
	last := messages[len(messages)-1]
	if content, ok := last.Content.(string); ok && strings.HasSuffix(content, token) {
		cleaned := make([]ChatCompletionMessageParam, len(messages))
		copy(cleaned, messages)
		last.Content = strings.TrimSuffix(content, token)
		cleaned[len(cleaned)-1] = last
		return cleaned
	}
	return messages
}

func (a *InceptionApi) streamCustomEndpoint(ctx context.Context, path string, body ChatCompletionCreateParams) Stream[ChatCompletionChunk] {
	endpoint := strings.TrimRight(a.APIBase, "/") + "/" + strings.TrimLeft(path, "/")
	payload := map[string]any{
		"model":             body.Model,
		"messages":          body.Messages,
		"max_tokens":        body.MaxTokens,
		"temperature":       body.Temperature,
		"top_p":             body.TopP,
		"frequency_penalty": body.FrequencyPenalty,
		"presence_penalty":  body.PresencePenalty,
		"stop":              body.Stop,
		"stream":            true,
	}
	resp, err := doRequest(ctx, http.MethodPost, endpoint, a.inceptionHeaders(), payload, a.Config.RequestOptions)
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
			delta, _ := choice["delta"].(map[string]any)
			deltaContent := stringValue(delta["content"])
			if deltaContent == "" {
				continue
			}
			chunk := ChatChunk(ChatChunkOptions{
				Content:      &deltaContent,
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

func (a *InceptionApi) nonStreamCustomEndpoint(ctx context.Context, path string, body ChatCompletionCreateParams) (*ChatCompletion, error) {
	endpoint := strings.TrimRight(a.APIBase, "/") + "/" + strings.TrimLeft(path, "/")
	payload := map[string]any{
		"model":             body.Model,
		"messages":          body.Messages,
		"max_tokens":        body.MaxTokens,
		"temperature":       body.Temperature,
		"top_p":             body.TopP,
		"frequency_penalty": body.FrequencyPenalty,
		"presence_penalty":  body.PresencePenalty,
		"stop":              body.Stop,
		"stream":            false,
	}
	resp, err := doRequest(ctx, http.MethodPost, endpoint, a.inceptionHeaders(), payload, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	result, err := decodeJSONResponse[ChatCompletion](resp)
	if err != nil {
		return nil, fmt.Errorf("inception endpoint %s failed: %w", path, err)
	}
	return result, nil
}
