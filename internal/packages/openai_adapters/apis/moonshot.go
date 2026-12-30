// 本文件：Moonshot/Kimi 适配器（OpenAI 兼容 + prompt_cache_options +
// 用 chat completion 的 [fill] 方式模拟 FIM）。
// 来源：packages/openai-adapters/src/apis/Moonshot.ts
package apis

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

const moonshotAPIBase = "https://api.moonshot.cn/v1/"

var kimiKPattern = regexp.MustCompile(`(?i)kimi-k(\d+)`)

// supportsCacheOptions 判断模型是否接受 cache-write 选项（K3 起）。
// 没有 K 代号的模型按未知处理，仍下发选项。
func supportsCacheOptions(model string) bool {
	if match := kimiKPattern.FindStringSubmatch(model); match != nil {
		v, _ := strconv.Atoi(match[1])
		return v >= 3
	}
	lower := strings.ToLower(model)
	return strings.Contains(lower, "kimi") || strings.Contains(lower, "moonshot")
}

// MoonshotApi 复用 OpenAI 适配器。
type MoonshotApi struct {
	*OpenAIApi
}

// NewMoonshotApi 构造 Moonshot 适配器。
func NewMoonshotApi(config LlmConfig) *MoonshotApi {
	if config.APIBase == "" {
		config.APIBase = moonshotAPIBase
	}
	config.Provider = "openai"
	api := &MoonshotApi{OpenAIApi: NewOpenAIApi(config)}
	api.ChatBodyModifier = func(body ChatCompletionCreateParams) ChatCompletionCreateParams {
		if !supportsCacheOptions(body.Model) {
			return body
		}
		policy := ResolveCachePolicy("moonshot", body.Model, "", CachePolicyOptions{})
		if policy.Retention == CacheRetentionNone {
			body.PromptCacheOptions = nil
			return body
		}
		body.PromptCacheOptions = map[string]any{
			"mode": "implicit",
			"ttl":  CacheTtlLabel(policy.TtlMs),
		}
		return body
	}
	return api
}

// FimStream 用带 [fill] 标记的单条 user 消息走 chat/completions。
func (a *MoonshotApi) FimStream(ctx context.Context, body FimCreateParamsStreaming) Stream[ChatCompletionChunk] {
	endpoint := strings.TrimRight(a.APIBase, "/") + "/chat/completions"
	prompt, _ := body.Prompt.(string)
	payload := map[string]any{
		"model": body.Model,
		"messages": []any{
			map[string]any{"role": "user", "content": prompt + "[fill]" + body.Suffix},
		},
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
			delta, _ := choice["delta"].(map[string]any)
			chunk := ChatChunk(ChatChunkOptions{
				Content:      contentString(delta["content"]),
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
func (a *MoonshotApi) List(ctx context.Context) ([]Model, error) {
	return nil, errNotImplemented
}
