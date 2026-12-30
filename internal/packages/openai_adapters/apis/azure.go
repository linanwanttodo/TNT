// Package apis 移植 openai-adapters 的各家 LLM 适配器与提示缓存策略。
//
// 本文件：Azure API 适配器——在 OpenAI 兼容协议上补 Azure 端点路径/查询参数，
// 过滤空文本片段，并跳过 Azure 内容过滤产生的空 choices 块。
// 来源：packages/openai-adapters/src/apis/Azure.ts
package apis

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

// AzureConfig 与 OpenAIConfig 字段一致；env 可带 apiVersion / apiType / deployment。
type AzureConfig = LlmConfig

// AzureApi 是 Azure OpenAI / Azure AI Foundry 适配器。
type AzureApi struct {
	*OpenAIApi
	defaultQuery map[string]string
}

// NewAzureApi 构造 Azure 适配器；Azure OpenAI 旧式 apiType 缺 deployment/apiVersion 时报错。
func NewAzureApi(config AzureConfig) (*AzureApi, error) {
	superConfig := config
	superConfig.Provider = "openai"
	api := &AzureApi{OpenAIApi: NewOpenAIApi(superConfig)}

	baseURL, defaultQuery, err := azureBaseURL(api.APIBase, config.Env)
	if err != nil {
		return nil, err
	}
	api.APIBase = baseURL
	api.defaultQuery = defaultQuery
	api.ChatBodyModifier = filterEmptyContentParts
	return api, nil
}

// isAzureOpenAI 判断 env.apiType 是否为需要 deployment/apiVersion 的 Azure OpenAI 形态。
func isAzureOpenAI(apiType string) bool {
	return apiType == "azure-openai" || apiType == "azure"
}

// azureBaseURL 从 apiBase 拆出默认查询参数并拼出 Azure 部署路径。
func azureBaseURL(apiBase string, env map[string]string) (string, map[string]string, error) {
	parsed, err := url.Parse(apiBase)
	if err != nil {
		return "", nil, err
	}
	queryParams := map[string]string{}
	for key, values := range parsed.Query() {
		// WHATWG URLSearchParams 遍历时同名参数后者覆盖前者。
		if len(values) > 0 {
			queryParams[key] = values[len(values)-1]
		}
	}

	parsed.Path = strings.TrimSuffix(parsed.Path, "/")
	parsed.RawQuery = ""

	if isAzureOpenAI(env["apiType"]) {
		deployment := env["deployment"]
		if deployment == "" {
			return "", nil, errString("`env.deployment` is a required configuration property for Azure OpenAI")
		}
		apiVersion := env["apiVersion"]
		if apiVersion == "" {
			return "", nil, errString("`env.apiVersion` is a required configuration property for Azure OpenAI")
		}
		basePathname := "openai/deployments/" + deployment
		if parsed.Path == "" || parsed.Path == "/" {
			parsed.Path = basePathname
		} else {
			parsed.Path = parsed.Path + "/" + basePathname
		}
		queryParams["api-version"] = apiVersion
	}

	return parsed.String(), queryParams, nil
}

type errString string

func (e errString) Error() string { return string(e) }

// endpoint 拼接端点并把 Azure 默认查询参数写进 URL。
func (a *AzureApi) endpoint(path string) string {
	endpoint := strings.TrimRight(a.APIBase, "/") + "/" + path
	if len(a.defaultQuery) == 0 {
		return endpoint
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return endpoint
	}
	query := parsed.Query()
	for k, v := range a.defaultQuery {
		query.Set(k, v)
	}
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

// filterEmptyContentParts 去掉消息里的空/纯空白文本片段；全空时保留原 content。
func filterEmptyContentParts(body ChatCompletionCreateParams) ChatCompletionCreateParams {
	if len(body.Messages) == 0 {
		return body
	}
	messages := make([]ChatCompletionMessageParam, len(body.Messages))
	for i, message := range body.Messages {
		parts, ok := message.Content.([]any)
		if !ok {
			messages[i] = message
			continue
		}
		filtered := make([]any, 0, len(parts))
		for _, raw := range parts {
			part, isMap := raw.(map[string]any)
			if isMap && part["type"] == "text" {
				text, _ := part["text"].(string)
				if strings.TrimSpace(text) == "" {
					continue
				}
			}
			filtered = append(filtered, raw)
		}
		cloned := message
		if len(filtered) > 0 {
			cloned.Content = filtered
		}
		messages[i] = cloned
	}
	body.Messages = messages
	return body
}

// ModifyChatBody 先走父类的兼容性修正，再过滤空内容片段。
func (a *AzureApi) ModifyChatBody(body ChatCompletionCreateParams) ChatCompletionCreateParams {
	return filterEmptyContentParts(a.OpenAIApi.ModifyChatBody(body))
}

// ChatCompletionNonStream 非流式对话补全。
func (a *AzureApi) ChatCompletionNonStream(ctx context.Context, body ChatCompletionCreateParams) (*ChatCompletion, error) {
	modified := a.ModifyChatBody(body)
	modified.Stream = false
	resp, err := doRequest(ctx, http.MethodPost, a.endpoint("chat/completions"), a.getHeaders(), modified, a.Config.RequestOptions)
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

// ChatCompletionStream 流式对话补全；跳过没有 choices 的块（Azure 内容过滤常见）。
func (a *AzureApi) ChatCompletionStream(ctx context.Context, body ChatCompletionCreateParams) Stream[ChatCompletionChunk] {
	modified := a.ModifyChatBody(body)
	modified.Stream = true
	resp, err := doRequest(ctx, http.MethodPost, a.endpoint("chat/completions"), a.getHeaders(), modified, a.Config.RequestOptions)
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
			var chunk ChatCompletionChunk
			if err := decodeMapTo(data, &chunk); err != nil {
				sendErr = err
				break
			}
			if len(chunk.Choices) == 0 {
				continue
			}
			if chunk.Usage != nil {
				chunk.Usage = NormalizeUsage(chunk.Usage)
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
		errCh <- sendErr
	}()
	return Stream[ChatCompletionChunk]{Ch: out, Err: errCh}
}

// CompletionNonStream 非流式文本补全。
func (a *AzureApi) CompletionNonStream(ctx context.Context, body CompletionCreateParams) (*Completion, error) {
	modified := a.OpenAIApi.ModifyCompletionBody(body)
	modified.Stream = false
	resp, err := doRequest(ctx, http.MethodPost, a.endpoint("completions"), a.getHeaders(), modified, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	return decodeJSONResponse[Completion](resp)
}

// CompletionStream 流式文本补全。
func (a *AzureApi) CompletionStream(ctx context.Context, body CompletionCreateParams) Stream[Completion] {
	modified := a.OpenAIApi.ModifyCompletionBody(body)
	modified.Stream = true
	resp, err := doRequest(ctx, http.MethodPost, a.endpoint("completions"), a.getHeaders(), modified, a.Config.RequestOptions)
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
func (a *AzureApi) FimStream(ctx context.Context, body FimCreateParamsStreaming) Stream[ChatCompletionChunk] {
	modified := a.OpenAIApi.ModifyFimBody(body)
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
	resp, err := doRequest(ctx, http.MethodPost, a.endpoint("fim/completions"), a.getHeaders(), payload, a.Config.RequestOptions)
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
func (a *AzureApi) Embed(ctx context.Context, body EmbeddingCreateParams) (*CreateEmbeddingResponse, error) {
	modified := a.OpenAIApi.ModifyEmbedBody(body)
	resp, err := doRequest(ctx, http.MethodPost, a.endpoint("embeddings"), a.getHeaders(), modified, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	return decodeJSONResponse[CreateEmbeddingResponse](resp)
}

// Rerank 重排。
func (a *AzureApi) Rerank(ctx context.Context, body RerankCreateParams) (*CreateRerankResponse, error) {
	modified := a.OpenAIApi.ModifyRerankBody(body)
	resp, err := doRequest(ctx, http.MethodPost, a.endpoint("rerank"), a.getHeaders(), modified, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	return decodeJSONResponse[CreateRerankResponse](resp)
}

// List 列出模型。
func (a *AzureApi) List(ctx context.Context) ([]Model, error) {
	resp, err := doRequest(ctx, http.MethodGet, a.endpoint("models"), a.getHeaders(), nil, a.Config.RequestOptions)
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
