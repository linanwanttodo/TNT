// 本文件：Cohere 适配器（chat/rerank/embed，走 Cohere 原生 /v1 接口）。
// 来源：packages/openai-adapters/src/apis/Cohere.ts
package apis

import (
	"context"
	"net/http"
	"strings"
)

const defaultCohereAPIBase = "https://api.cohere.com/v1"

// CohereApi 实现 BaseLlmApi。
type CohereApi struct {
	Config  LlmConfig
	APIBase string
}

// CohereMaxStopSequences 是 Cohere 支持的停止序列上限。
const CohereMaxStopSequences = 5

// NewCohereApi 构造 Cohere 适配器；基地址保证以 /v1 结尾。
func NewCohereApi(config LlmConfig) *CohereApi {
	base := strings.TrimRight(config.APIBase, "/")
	if strings.TrimSpace(config.APIBase) == "" {
		base = defaultCohereAPIBase
	}
	base = strings.TrimRight(base, "/")
	if !strings.HasSuffix(base, "/v1") {
		base += "/v1"
	}
	return &CohereApi{Config: config, APIBase: base}
}

func (a *CohereApi) endpoint(path string) string {
	return strings.TrimRight(a.APIBase, "/") + "/" + strings.TrimLeft(path, "/")
}

func (a *CohereApi) convertMessages(messages []ChatCompletionMessageParam) []map[string]any {
	out := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		role := "USER"
		if message.Role == "assistant" {
			role = "CHATBOT"
		}
		out = append(out, map[string]any{"role": role, "message": message.Content})
	}
	return out
}

func (a *CohereApi) convertBody(body ChatCompletionCreateParams) map[string]any {
	messages := body.Messages
	var lastContent any
	var preamble any
	if len(messages) > 0 {
		lastContent = messages[len(messages)-1].Content
	}
	var history []ChatCompletionMessageParam
	for i, message := range messages {
		if i == len(messages)-1 {
			continue
		}
		if message.Role == "system" {
			if preamble == nil {
				preamble = message.Content
			}
			continue
		}
		history = append(history, message)
	}
	if len(messages) > 0 {
		// preamble 取第一条 system 消息，与 TS 的 find 语义一致。
		for _, message := range messages {
			if message.Role == "system" {
				preamble = message.Content
				break
			}
		}
	}
	var stop any
	if stops := stopStrings(body.Stop); len(stops) > 0 {
		if len(stops) > CohereMaxStopSequences {
			stops = stops[:CohereMaxStopSequences]
		}
		stop = stops
	}
	return map[string]any{
		"message":           lastContent,
		"chat_history":      a.convertMessages(history),
		"preamble":          preamble,
		"model":             body.Model,
		"stream":            body.Stream,
		"temperature":       body.Temperature,
		"max_tokens":        body.MaxTokens,
		"p":                 body.TopP,
		"stop_sequences":    stop,
		"frequency_penalty": body.FrequencyPenalty,
		"presence_penalty":  body.PresencePenalty,
	}
}

func stopStrings(stop any) []string {
	switch v := stop.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		if v == "" {
			return nil
		}
		return []string{v}
	default:
		return nil
	}
}

func (a *CohereApi) headers() map[string]string {
	return map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + a.Config.APIKey,
	}
}

// ChatCompletionNonStream 非流式对话补全。
func (a *CohereApi) ChatCompletionNonStream(ctx context.Context, body ChatCompletionCreateParams) (*ChatCompletion, error) {
	resp, err := doRequest(ctx, http.MethodPost, a.endpoint("chat"), a.headers(), a.convertBody(body), a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == 499 {
		resp.Body.Close()
		return EmptyChatCompletion(), nil
	}
	data, err := decodeJSONResponse[struct {
		ID           string `json:"id"`
		Text         string `json:"text"`
		FinishReason string `json:"finish_reason"`
		Meta         struct {
			Tokens struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
			} `json:"tokens"`
		} `json:"meta"`
	}](resp)
	if err != nil {
		return nil, err
	}
	inputTokens := data.Meta.Tokens.InputTokens
	outputTokens := data.Meta.Tokens.OutputTokens
	return ChatCompletionResult(ChatCompletionResultOptions{
		Model:        body.Model,
		ID:           &data.ID,
		Content:      &data.Text,
		FinishReason: FinishReasonFromProvider(data.FinishReason, false),
		Usage: &CompletionUsage{
			PromptTokens:     inputTokens,
			CompletionTokens: outputTokens,
			TotalTokens:      inputTokens + outputTokens,
		},
	}), nil
}

// ChatCompletionStream 逐行 JSON 流式对话补全。
func (a *CohereApi) ChatCompletionStream(ctx context.Context, body ChatCompletionCreateParams) Stream[ChatCompletionChunk] {
	payload := a.convertBody(body)
	payload["stream"] = true
	resp, err := doRequest(ctx, http.MethodPost, a.endpoint("chat"), a.headers(), payload, a.Config.RequestOptions)
	if err != nil {
		return errorStream[ChatCompletionChunk](err)
	}
	raw := streamJSON(ctx, resp)
	out := make(chan ChatCompletionChunk)
	errCh := make(chan error, 1)
	go func() {
		defer close(out)
		var sendErr error
		for data := range raw.Ch {
			eventType := stringValue(data["event_type"])
			switch eventType {
			case "stream-end":
				finishRaw := ""
				if response, ok := data["response"].(map[string]any); ok {
					finishRaw = stringValue(response["finish_reason"])
				}
				if finishRaw == "" {
					finishRaw = stringValue(data["finish_reason"])
				}
				finish := FinishReasonFromProvider(finishRaw, false)
				if finish == nil {
					finish = stringPtr("stop")
				}
				chunk := ChatChunk(ChatChunkOptions{Model: body.Model, FinishReason: finish})
				select {
				case out <- chunk:
				case <-ctx.Done():
					sendErr = ctx.Err()
				}
			case "text-generation":
				id := stringValue(data["id"])
				text := stringValue(data["text"])
				chunk := ChatCompletionChunk{
					ID:      id,
					Object:  "chat.completion.chunk",
					Model:   body.Model,
					Created: nowMillis(),
					Choices: []ChatCompletionChunkChoice{{
						Index:        0,
						FinishReason: nil,
						Delta:        ChatCompletionDelta{Role: "assistant", Content: &text},
					}},
				}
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

// CompletionNonStream 未实现。
func (a *CohereApi) CompletionNonStream(ctx context.Context, body CompletionCreateParams) (*Completion, error) {
	return nil, errNotImplemented
}

// CompletionStream 未实现。
func (a *CohereApi) CompletionStream(ctx context.Context, body CompletionCreateParams) Stream[Completion] {
	return errorStream[Completion](errNotImplemented)
}

// FimStream 未实现。
func (a *CohereApi) FimStream(ctx context.Context, body FimCreateParamsStreaming) Stream[ChatCompletionChunk] {
	return errorStream[ChatCompletionChunk](errNotImplemented)
}

// Rerank 重排。
func (a *CohereApi) Rerank(ctx context.Context, body RerankCreateParams) (*CreateRerankResponse, error) {
	headers := map[string]string{
		"Content-Type":  "application/json",
		"Accept":        "application/json",
		"x-api-key":     a.Config.APIKey,
		"Authorization": "Bearer " + a.Config.APIKey,
	}
	resp, err := doRequest(ctx, http.MethodPost, a.endpoint("rerank"), headers, body, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	data, err := decodeJSONResponse[struct {
		Results []struct {
			Index          int     `json:"index"`
			RelevanceScore float64 `json:"relevance_score"`
		} `json:"results"`
	}](resp)
	if err != nil {
		return nil, err
	}
	out := &CreateRerankResponse{Object: "list", Model: body.Model, Usage: RerankUsage{TotalTokens: 0}}
	for _, result := range data.Results {
		out.Data = append(out.Data, CreateRerankItem{Index: result.Index, RelevanceScore: result.RelevanceScore})
	}
	return out, nil
}

// Embed 向量化（输入类型固定为 search_document）。
func (a *CohereApi) Embed(ctx context.Context, body EmbeddingCreateParams) (*CreateEmbeddingResponse, error) {
	var texts []any
	switch input := body.Input.(type) {
	case string:
		texts = []any{input}
	case []string:
		for _, item := range input {
			texts = append(texts, item)
		}
	default:
		if items, ok := body.Input.([]any); ok {
			texts = items
		}
	}
	payload := map[string]any{
		"texts":      texts,
		"model":      body.Model,
		"input_type": "search_document",
	}
	resp, err := doRequest(ctx, http.MethodPost, a.endpoint("embed"), a.headers(), payload, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	data, err := decodeJSONResponse[struct {
		Embeddings [][]float64 `json:"embeddings"`
	}](resp)
	if err != nil {
		return nil, err
	}
	usage := EmbeddingUsage{TotalTokens: 0, PromptTokens: 0}
	return Embedding(EmbeddingOptions{Model: body.Model, Usage: &usage, Data: data.Embeddings}), nil
}

// List 未实现。
func (a *CohereApi) List(ctx context.Context) ([]Model, error) {
	return nil, errNotImplemented
}
