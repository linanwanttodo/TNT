// 本文件：IBM watsonx 适配器（Bearer 令牌换取 + 文本生成流式端点）。
// 来源：packages/openai-adapters/src/apis/WatsonX.ts
package apis

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// WatsonXApi 实现 BaseLlmApi。
type WatsonXApi struct {
	Config       LlmConfig
	APIBase      string
	APIVersion   string
	ProjectID    string
	DeploymentID string
}

// NewWatsonXApi 构造 watsonx 适配器。
func NewWatsonXApi(config LlmConfig) *WatsonXApi {
	base := config.APIBase
	if base == "" {
		base = "https://us-south.ml.cloud.ibm.com"
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	version := "2023-05-29"
	if v := config.Env["apiVersion"]; v != "" {
		version = v
	}
	return &WatsonXApi{
		Config:       config,
		APIBase:      base,
		APIVersion:   version,
		ProjectID:    config.Env["projectId"],
		DeploymentID: config.Env["deploymentId"],
	}
}

// BearerToken 是换取到的访问令牌。
type BearerToken struct {
	Token      string
	Expiration int64
}

// GetBearerToken 换取访问令牌：SaaS 走 IAM，Software 走 icp4d authorize。
func (a *WatsonXApi) GetBearerToken(ctx context.Context) (*BearerToken, error) {
	if strings.Contains(a.APIBase, "cloud.ibm.com") {
		endpoint := "https://iam.cloud.ibm.com/identity/token?apikey=" + a.Config.APIKey +
			"&grant_type=urn:ibm:params:oauth:grant-type:apikey"
		headers := map[string]string{
			"Content-Type": "application/x-www-form-urlencoded",
			"Accept":       "application/json",
		}
		resp, err := doRequest(ctx, http.MethodPost, endpoint, headers, nil, a.Config.RequestOptions)
		if err != nil {
			return nil, err
		}
		data, err := decodeJSONResponse[map[string]any](resp)
		if err != nil {
			return nil, err
		}
		token := stringValue((*data)["access_token"])
		var expiration int64
		if v, ok := (*data)["expiration"].(float64); ok {
			expiration = int64(v)
		}
		return &BearerToken{Token: token, Expiration: expiration}, nil
	}
	decoded, _ := base64.StdEncoding.DecodeString(a.Config.APIKey)
	parts := strings.SplitN(string(decoded), ":", 2)
	username := ""
	apiKey := ""
	if len(parts) > 0 {
		username = strings.TrimSpace(parts[0])
	}
	if len(parts) > 1 {
		apiKey = strings.TrimSpace(parts[1])
	}
	headers := map[string]string{
		"Content-Type": "application/json",
		"Accept":       "application/json",
	}
	payload := map[string]any{"username": username, "api_key": apiKey}
	resp, err := doRequest(ctx, http.MethodPost, a.APIBase+"icp4d-api/v1/authorize", headers, payload, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	data, err := decodeJSONResponse[map[string]any](resp)
	if err != nil {
		return nil, err
	}
	token := stringValue((*data)["access_token"])
	if token == "" {
		token = stringValue((*data)["token"])
	}
	return &BearerToken{Token: token, Expiration: 0}, nil
}

func (a *WatsonXApi) getEndpoint(endpoint string) string {
	deployment := ""
	if a.DeploymentID != "" {
		deployment = "deployments/" + a.DeploymentID + "/"
	}
	return a.APIBase + "ml/v1/" + deployment + "text/" + endpoint + "_stream?version=" + a.APIVersion
}

func (a *WatsonXApi) convertBody(body ChatCompletionCreateParams) map[string]any {
	var stopSequences any
	if body.Stop != nil {
		stops := stopStrings(body.Stop)
		if len(stops) > 0 {
			filtered := make([]string, 0, len(stops))
			for _, s := range stops {
				if strings.TrimSpace(s) != "" {
					filtered = append(filtered, s)
				}
			}
			stopSequences = filtered
		}
	}
	maxTokens := 1024
	if body.MaxTokens != nil {
		maxTokens = *body.MaxTokens
	}
	payload := map[string]any{
		"messages":          body.Messages,
		"max_tokens":        maxTokens,
		"stop":              stopSequences,
		"frequency_penalty": body.FrequencyPenalty,
		"presence_penalty":  body.PresencePenalty,
	}
	if a.DeploymentID == "" {
		payload["model_id"] = body.Model
		payload["project_id"] = a.ProjectID
	}
	if body.Temperature != nil {
		payload["temperature"] = *body.Temperature
	}
	if body.TopP != nil {
		payload["top_p"] = *body.TopP
	}
	if len(body.Tools) > 0 {
		payload["tools"] = body.Tools
		if body.ToolChoice != nil {
			payload["tool_choice"] = body.ToolChoice
		} else {
			payload["tool_choice_option"] = "auto"
		}
	}
	return payload
}

func (a *WatsonXApi) getHeaders(ctx context.Context) (map[string]string, error) {
	bearer, err := a.GetBearerToken(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + bearer.Token,
	}, nil
}

// ChatCompletionNonStream 通过流式接口聚合出完整补全。
func (a *WatsonXApi) ChatCompletionNonStream(ctx context.Context, body ChatCompletionCreateParams) (*ChatCompletion, error) {
	streaming := body
	streaming.Stream = true
	chunks, err := a.ChatCompletionStream(ctx, streaming).Collect()
	if err != nil {
		return nil, err
	}
	var content strings.Builder
	var finishReason string
	for _, chunk := range chunks {
		if len(chunk.Choices) > 0 {
			if chunk.Choices[0].Delta.Content != nil {
				content.WriteString(*chunk.Choices[0].Delta.Content)
			}
			if chunk.Choices[0].FinishReason != nil {
				finishReason = *chunk.Choices[0].FinishReason
			}
		}
	}
	text := content.String()
	return ChatCompletionResult(ChatCompletionResultOptions{
		Content:      &text,
		Model:        body.Model,
		FinishReason: FinishReasonFromProvider(finishReason, false),
	}), nil
}

// ChatCompletionStream 调用 text/chat_stream 并透传 choices[0] 存在的块。
func (a *WatsonXApi) ChatCompletionStream(ctx context.Context, body ChatCompletionCreateParams) Stream[ChatCompletionChunk] {
	headers, err := a.getHeaders(ctx)
	if err != nil {
		return errorStream[ChatCompletionChunk](err)
	}
	payload := a.convertBody(body)
	payload["time_limit"] = 8000
	payload["stream"] = true
	resp, err := doRequest(ctx, http.MethodPost, a.getEndpoint("chat"), headers, payload, a.Config.RequestOptions)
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
			var chunk ChatCompletionChunk
			if err := decodeMapTo(data, &chunk); err != nil {
				sendErr = err
				break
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

// CompletionNonStream 未实现。
func (a *WatsonXApi) CompletionNonStream(ctx context.Context, body CompletionCreateParams) (*Completion, error) {
	return nil, errNotImplemented
}

// CompletionStream 调用 text/generation_stream 并解析生成结果。
func (a *WatsonXApi) CompletionStream(ctx context.Context, body CompletionCreateParams) Stream[Completion] {
	headers, err := a.getHeaders(ctx)
	if err != nil {
		return errorStream[Completion](err)
	}
	maxTokens := 1024
	if body.MaxTokens != nil {
		maxTokens = *body.MaxTokens
	}
	decodingMethod := "greedy"
	if body.Temperature != nil && *body.Temperature != 0 {
		decodingMethod = "sample"
	}
	stops := stopStrings(body.Stop)
	if stops == nil {
		stops = []string{}
	}
	repetitionPenalty := 1.0
	if body.FrequencyPenalty != nil {
		repetitionPenalty = *body.FrequencyPenalty
	}
	params := map[string]any{
		"decoding_method":       decodingMethod,
		"max_new_tokens":        maxTokens,
		"min_new_tokens":        1,
		"stop_sequences":        stops,
		"include_stop_sequence": false,
		"repetition_penalty":    repetitionPenalty,
		"top_k":                 100,
	}
	if body.Temperature != nil {
		params["temperature"] = *body.Temperature
	}
	if body.TopP != nil {
		params["top_p"] = *body.TopP
	}
	payload := map[string]any{"input": body.Prompt, "parameters": params}
	if a.DeploymentID == "" {
		payload["model_id"] = body.Model
		payload["project_id"] = a.ProjectID
	}
	resp, err := doRequest(ctx, http.MethodPost, a.getEndpoint("generation"), headers, payload, a.Config.RequestOptions)
	if err != nil {
		return errorStream[Completion](err)
	}
	raw := streamSSE(ctx, resp)
	out := make(chan Completion)
	errCh := make(chan error, 1)
	go func() {
		defer close(out)
		var sendErr error
		var stopReason string
		for value := range raw.Ch {
			generatedChunk := ""
			if results, ok := value["results"].([]any); ok {
				for _, item := range results {
					result, _ := item.(map[string]any)
					if result == nil {
						continue
					}
					generatedChunk += stringValue(result["generated_text"])
					if reason := stringValue(result["stop_reason"]); reason != "" && reason != "not_finished" {
						stopReason = reason
					}
				}
			}
			if generatedChunk == "" {
				continue
			}
			// 传统 completion 类型没有 null finish：max_tokens 归为 length，其余归 stop。
			finish := "stop"
			switch {
			case FinishReasonFromProvider(stopReason, false) != nil && *FinishReasonFromProvider(stopReason, false) == "length":
				finish = "length"
			case FinishReasonFromProvider(stopReason, false) != nil && *FinishReasonFromProvider(stopReason, false) == "content_filter":
				finish = "content_filter"
			}
			item := Completion{
				ID:      fmt.Sprintf("watsonx-%d", nowMillis()),
				Object:  "text_completion",
				Created: nowMillis(),
				Model:   body.Model,
				Choices: []CompletionChoice{{Text: generatedChunk, Index: 0, FinishReason: &finish}},
			}
			select {
			case out <- item:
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
	return Stream[Completion]{Ch: out, Err: errCh}
}

// FimStream 未实现。
func (a *WatsonXApi) FimStream(ctx context.Context, body FimCreateParamsStreaming) Stream[ChatCompletionChunk] {
	return errorStream[ChatCompletionChunk](errNotImplemented)
}

// Embed 未实现。
func (a *WatsonXApi) Embed(ctx context.Context, body EmbeddingCreateParams) (*CreateEmbeddingResponse, error) {
	return nil, errNotImplemented
}

// Rerank 未实现。
func (a *WatsonXApi) Rerank(ctx context.Context, body RerankCreateParams) (*CreateRerankResponse, error) {
	return nil, errNotImplemented
}

// List 未实现。
func (a *WatsonXApi) List(ctx context.Context) ([]Model, error) {
	return nil, errNotImplemented
}

var _ = json.Marshal
