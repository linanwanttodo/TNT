// 本文件：OpenAI 适配器（OpenAIApi）——兼容 OpenAI 线协议的通用客户端，
// 其余兼容 provider（DeepSeek/Moonshot/Ollama 等）以组合或委托方式复用。
// 来源：packages/openai-adapters/src/apis/OpenAI.ts
package apis

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

const defaultOpenAIAPIBase = "https://api.openai.com/v1/"

// OpenAIApi 实现 BaseLlmApi，直连 OpenAI 兼容 HTTP 接口。
type OpenAIApi struct {
	Config  LlmConfig
	APIBase string
	// ChatBodyModifier 由子类在构造时设置，在默认修正之后再对请求体加工。
	ChatBodyModifier func(ChatCompletionCreateParams) ChatCompletionCreateParams
}

// NewOpenAIApi 构造 OpenAI 适配器。
func NewOpenAIApi(config LlmConfig) *OpenAIApi {
	base := config.APIBase
	if base == "" {
		base = defaultOpenAIAPIBase
	}
	return &OpenAIApi{Config: config, APIBase: base}
}

// ModifyChatBody 对对话请求做兼容性修正（usage 流选项、max_completion_tokens、
// developer 角色、parallel_tool_calls）。
func (a *OpenAIApi) ModifyChatBody(body ChatCompletionCreateParams) ChatCompletionCreateParams {
	if body.Stream && (a.Config.StreamOptions == nil || *a.Config.StreamOptions) {
		body.StreamOptions = &StreamOptions{IncludeUsage: true}
	}
	// DeepSeek reasoner 使用 max_completion_tokens 而非 max_tokens。
	if body.MaxTokens != nil && (strings.Contains(a.APIBase, "api.deepseek.com") || strings.Contains(body.Model, "deepseek-reasoner")) {
		body.MaxCompletionTokens = body.MaxTokens
		body.MaxTokens = nil
	}
	isOfficial := a.APIBase == defaultOpenAIAPIBase
	if isOfficial {
		if strings.HasPrefix(body.Model, "o") || strings.Contains(body.Model, "gpt-5") {
			body.MaxCompletionTokens = body.MaxTokens
			body.MaxTokens = nil
			messages := make([]ChatCompletionMessageParam, len(body.Messages))
			for i, message := range body.Messages {
				if message.Role == "system" {
					message.Role = "developer"
				}
				messages[i] = message
			}
			body.Messages = messages
		}
		if len(body.Tools) > 0 && !strings.HasPrefix(body.Model, "o3") {
			parallel := false
			body.ParallelToolCalls = &parallel
		}
	}
	if a.ChatBodyModifier != nil {
		body = a.ChatBodyModifier(body)
	}
	return body
}

// CarriesInHistorySystemMessages 对话请求会转发全部消息，故 system 消息可到达。
func (a *OpenAIApi) CarriesInHistorySystemMessages(model string) bool {
	return !a.shouldUseResponsesEndpoint(model)
}

func (a *OpenAIApi) shouldUseResponsesEndpoint(model string) bool {
	if a.Config.UseResponsesAPI != nil && !*a.Config.UseResponsesAPI {
		return false
	}
	return a.APIBase == defaultOpenAIAPIBase && IsResponsesModel(model)
}

// ModifyCompletionBody 文本补全请求的空钩子，供子类覆盖。
func (a *OpenAIApi) ModifyCompletionBody(body CompletionCreateParams) CompletionCreateParams {
	return body
}

// ModifyEmbedBody 向量化请求的空钩子。
func (a *OpenAIApi) ModifyEmbedBody(body EmbeddingCreateParams) EmbeddingCreateParams {
	return body
}

// ModifyFimBody FIM 请求的空钩子。
func (a *OpenAIApi) ModifyFimBody(body FimCreateParamsStreaming) FimCreateParamsStreaming {
	return body
}

// ModifyRerankBody 重排请求的空钩子。
func (a *OpenAIApi) ModifyRerankBody(body RerankCreateParams) RerankCreateParams {
	return body
}

func (a *OpenAIApi) getHeaders() map[string]string {
	return map[string]string{
		"Content-Type":  "application/json",
		"Accept":        "application/json",
		"x-api-key":     a.Config.APIKey,
		"Authorization": "Bearer " + a.Config.APIKey,
	}
}

func (a *OpenAIApi) chatEndpoint() string {
	return strings.TrimRight(a.APIBase, "/") + "/chat/completions"
}

// ChatCompletionNonStream 非流式对话补全。
func (a *OpenAIApi) ChatCompletionNonStream(ctx context.Context, body ChatCompletionCreateParams) (*ChatCompletion, error) {
	if a.shouldUseResponsesEndpoint(body.Model) {
		response, err := a.ResponsesNonStream(ctx, body)
		if err != nil {
			return nil, err
		}
		return ResponseToChatCompletion(response), nil
	}
	modified := a.ModifyChatBody(body)
	modified.Stream = false
	// TS 发送显式的 stream:false；omitempty 会丢掉它，接收端就当成流式分支。
	if modified.Extra == nil {
		modified.Extra = map[string]any{}
	}
	modified.Extra["stream"] = false
	resp, err := doRequest(ctx, http.MethodPost, a.chatEndpoint(), a.getHeaders(), modified, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	result, err := decodeJSONResponse[ChatCompletion](resp)
	if err != nil {
		return nil, err
	}
	result.Usage = NormalizeUsage(result.Usage)
	return result, nil
}

// ChatCompletionStream 流式对话补全。
func (a *OpenAIApi) ChatCompletionStream(ctx context.Context, body ChatCompletionCreateParams) Stream[ChatCompletionChunk] {
	if a.shouldUseResponsesEndpoint(body.Model) {
		return a.ResponsesStream(ctx, body)
	}
	modified := a.ModifyChatBody(body)
	modified.Stream = true
	resp, err := doRequest(ctx, http.MethodPost, a.chatEndpoint(), a.getHeaders(), modified, a.Config.RequestOptions)
	if err != nil {
		return errorStream[ChatCompletionChunk](err)
	}
	raw := streamSSE(ctx, resp)

	out := make(chan ChatCompletionChunk)
	errCh := make(chan error, 1)
	go func() {
		defer close(out)
		var lastWithUsage *ChatCompletionChunk
		var sendErr error
		for data := range raw.Ch {
			var chunk ChatCompletionChunk
			if err := decodeMapTo(data, &chunk); err != nil {
				sendErr = err
				break
			}
			// 用量块留到最后发出，保证内容块先到。
			if chunk.Usage != nil {
				chunk.Usage = NormalizeUsage(chunk.Usage)
				copyChunk := chunk
				lastWithUsage = &copyChunk
				continue
			}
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
		if lastWithUsage != nil && sendErr == nil {
			select {
			case out <- *lastWithUsage:
			case <-ctx.Done():
				sendErr = ctx.Err()
			}
		}
		errCh <- sendErr
	}()
	return Stream[ChatCompletionChunk]{Ch: out, Err: errCh}
}

func decodeMapTo(data map[string]any, out any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func (a *OpenAIApi) completionEndpoint() string {
	return strings.TrimRight(a.APIBase, "/") + "/completions"
}

// CompletionNonStream 非流式文本补全。
func (a *OpenAIApi) CompletionNonStream(ctx context.Context, body CompletionCreateParams) (*Completion, error) {
	modified := a.ModifyCompletionBody(body)
	modified.Stream = false
	resp, err := doRequest(ctx, http.MethodPost, a.completionEndpoint(), a.getHeaders(), modified, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	return decodeJSONResponse[Completion](resp)
}

// CompletionStream 流式文本补全。
func (a *OpenAIApi) CompletionStream(ctx context.Context, body CompletionCreateParams) Stream[Completion] {
	modified := a.ModifyCompletionBody(body)
	modified.Stream = true
	resp, err := doRequest(ctx, http.MethodPost, a.completionEndpoint(), a.getHeaders(), modified, a.Config.RequestOptions)
	if err != nil {
		return errorStream[Completion](err)
	}
	raw := streamSSE(ctx, resp)
	return mapStream(raw, func(data map[string]any) Completion {
		var chunk Completion
		_ = decodeMapTo(data, &chunk)
		return chunk
	})
}

// FimStream 流式 FIM 补全。
func (a *OpenAIApi) FimStream(ctx context.Context, body FimCreateParamsStreaming) Stream[ChatCompletionChunk] {
	endpoint := strings.TrimRight(a.APIBase, "/") + "/fim/completions"
	modified := a.ModifyFimBody(body)
	payload := map[string]any{
		"model":                 modified.Model,
		"prompt":                modified.Prompt,
		"suffix":                modified.Suffix,
		"max_tokens":            modified.MaxTokens,
		"max_completion_tokens": modified.MaxCompletionTokens,
		"temperature":           modified.Temperature,
		"top_p":                 modified.TopP,
		"frequency_penalty":     modified.FrequencyPenalty,
		"presence_penalty":      modified.PresencePenalty,
		"stop":                  modified.Stop,
		"stream":                true,
	}
	resp, err := doRequest(ctx, http.MethodPost, endpoint, a.getHeaders(), payload, a.Config.RequestOptions)
	if err != nil {
		return errorStream[ChatCompletionChunk](err)
	}
	raw := streamSSE(ctx, resp)
	errCh := make(chan error, 1)
	out := make(chan ChatCompletionChunk)
	go func() {
		defer close(out)
		var sendErr error
		for data := range raw.Ch {
			var chunk ChatCompletionChunk
			if err := decodeMapTo(data, &chunk); err != nil {
				sendErr = err
				break
			}
			if len(chunk.Choices) > 0 {
				select {
				case out <- chunk:
				case <-ctx.Done():
					sendErr = ctx.Err()
				}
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

// Embed 向量化。
func (a *OpenAIApi) Embed(ctx context.Context, body EmbeddingCreateParams) (*CreateEmbeddingResponse, error) {
	modified := a.ModifyEmbedBody(body)
	endpoint := strings.TrimRight(a.APIBase, "/") + "/embeddings"
	resp, err := doRequest(ctx, http.MethodPost, endpoint, a.getHeaders(), modified, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	return decodeJSONResponse[CreateEmbeddingResponse](resp)
}

// Rerank 重排。
func (a *OpenAIApi) Rerank(ctx context.Context, body RerankCreateParams) (*CreateRerankResponse, error) {
	endpoint := strings.TrimRight(a.APIBase, "/") + "/rerank"
	modified := a.ModifyRerankBody(body)
	resp, err := doRequest(ctx, http.MethodPost, endpoint, a.getHeaders(), modified, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	return decodeJSONResponse[CreateRerankResponse](resp)
}

// List 列出模型。
func (a *OpenAIApi) List(ctx context.Context) ([]Model, error) {
	endpoint := strings.TrimRight(a.APIBase, "/") + "/models"
	resp, err := doRequest(ctx, http.MethodGet, endpoint, a.getHeaders(), nil, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	payload, err := decodeJSONResponse[struct {
		Data []Model `json:"data"`
	}](resp)
	if err != nil {
		return nil, err
	}
	return payload.Data, nil
}

// ResponsesNonStream 调用 Responses API 的非流式接口。
func (a *OpenAIApi) ResponsesNonStream(ctx context.Context, body ChatCompletionCreateParams) (*Response, error) {
	body.Stream = false
	params := ToResponsesParams(body)
	endpoint := strings.TrimRight(a.APIBase, "/") + "/responses"
	resp, err := doRequest(ctx, http.MethodPost, endpoint, a.getHeaders(), params, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	return decodeJSONResponse[Response](resp)
}

// ResponsesStream 调用 Responses API 的流式接口并转成 ChatCompletionChunk。
func (a *OpenAIApi) ResponsesStream(ctx context.Context, body ChatCompletionCreateParams) Stream[ChatCompletionChunk] {
	body.Stream = true
	params := ToResponsesParams(body)
	endpoint := strings.TrimRight(a.APIBase, "/") + "/responses"
	resp, err := doRequest(ctx, http.MethodPost, endpoint, a.getHeaders(), params, a.Config.RequestOptions)
	if err != nil {
		return errorStream[ChatCompletionChunk](err)
	}
	state := CreateResponsesStreamState(body.Model)
	raw := streamSSE(ctx, resp)
	out := make(chan ChatCompletionChunk)
	errCh := make(chan error, 1)
	go func() {
		defer close(out)
		var sendErr error
		for event := range raw.Ch {
			chunk := FromResponsesChunk(state, event)
			if chunk == nil {
				continue
			}
			select {
			case out <- *chunk:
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

// String 返回适配器标识，便于日志。
func (a *OpenAIApi) String() string {
	return fmt.Sprintf("OpenAIApi(%s)", a.APIBase)
}
