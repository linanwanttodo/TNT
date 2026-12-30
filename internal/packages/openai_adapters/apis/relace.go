// 本文件：Relace 适配器（只支持 /v1/code/apply 的流式 apply；非流式由流式聚合）。
// 来源：packages/openai-adapters/src/apis/Relace.ts
package apis

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

const defaultRelaceAPIBase = "https://instantapply.endpoint.relace.run/v1/"

// RelaceApi 实现 BaseLlmApi。
type RelaceApi struct {
	Config  LlmConfig
	APIBase string
}

// NewRelaceApi 构造 Relace 适配器（基地址保证以 / 结尾）。
func NewRelaceApi(config LlmConfig) *RelaceApi {
	base := config.APIBase
	if base == "" {
		base = defaultRelaceAPIBase
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return &RelaceApi{Config: config, APIBase: base}
}

// ChatCompletionNonStream 通过流式聚合得到完整补全。
func (a *RelaceApi) ChatCompletionNonStream(ctx context.Context, body ChatCompletionCreateParams) (*ChatCompletion, error) {
	var content strings.Builder
	var usage *CompletionUsage
	streamingBody := body
	streamingBody.Stream = true
	chunks, err := a.ChatCompletionStream(ctx, streamingBody).Collect()
	if err != nil {
		return nil, err
	}
	for _, chunk := range chunks {
		if len(chunk.Choices) > 0 {
			if chunk.Choices[0].Delta.Content != nil {
				content.WriteString(*chunk.Choices[0].Delta.Content)
			}
		}
		if chunk.Usage != nil {
			usage = chunk.Usage
		}
	}
	text := content.String()
	return ChatCompletionResult(ChatCompletionResultOptions{Content: &text, Model: body.Model, Usage: usage}), nil
}

// ChatCompletionStream 调用 code/apply 并产出合并后的代码与用量块。
func (a *RelaceApi) ChatCompletionStream(ctx context.Context, body ChatCompletionCreateParams) Stream[ChatCompletionChunk] {
	headers := map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + a.Config.APIKey,
	}
	initialCode := ""
	predictionContent := ""
	if body.Extra != nil {
		if prediction, ok := body.Extra["prediction"].(map[string]any); ok {
			predictionContent = stringValue(prediction["content"])
		}
	}
	if predictionContent != "" {
		initialCode = predictionContent
	}
	var userContent any
	for _, message := range body.Messages {
		if message.Role == "user" {
			userContent = message.Content
			break
		}
	}
	if userContent == nil {
		return errorStream[ChatCompletionChunk](errors.New("No edit snippet provided."))
	}
	editSnippet := ""
	switch content := userContent.(type) {
	case string:
		editSnippet = content
	case []any:
		var parts []string
		for _, item := range content {
			if part, ok := item.(map[string]any); ok && part["type"] == "text" {
				parts = append(parts, stringValue(part["text"]))
			}
		}
		editSnippet = strings.Join(parts, "")
	}

	out := make(chan ChatCompletionChunk)
	errCh := make(chan error, 1)
	go func() {
		defer close(out)
		var sendErr error
		defer func() { errCh <- sendErr }()
		payload := map[string]any{"initialCode": initialCode, "editSnippet": editSnippet}
		response, err := doRequest(ctx, http.MethodPost, a.APIBase+"code/apply", headers, payload, a.Config.RequestOptions)
		if err != nil {
			sendErr = err
			return
		}
		if response.StatusCode == 499 {
			response.Body.Close()
			return
		}
		result, err := decodeJSONResponse[struct {
			MergedCode string `json:"mergedCode"`
			Usage      struct {
				PromptTokens     *int `json:"prompt_tokens"`
				CompletionTokens *int `json:"completion_tokens"`
				TotalTokens      int  `json:"total_tokens"`
			} `json:"usage"`
		}](response)
		if err != nil {
			sendErr = err
			return
		}
		merged := result.MergedCode
		select {
		case out <- ChatChunk(ChatChunkOptions{Content: &merged, Model: body.Model}):
		case <-ctx.Done():
			sendErr = ctx.Err()
			return
		}
		promptTokens := 0
		if result.Usage.PromptTokens != nil {
			promptTokens = *result.Usage.PromptTokens
		}
		completionTokens := 0
		if result.Usage.CompletionTokens != nil {
			completionTokens = *result.Usage.CompletionTokens
		}
		usageChunk := UsageChatChunk(UsageChatChunkOptions{
			Model: body.Model,
			Usage: &CompletionUsage{
				PromptTokens:     promptTokens,
				CompletionTokens: completionTokens,
				TotalTokens:      result.Usage.TotalTokens,
			},
		})
		select {
		case out <- usageChunk:
		case <-ctx.Done():
			sendErr = ctx.Err()
		}
	}()
	return Stream[ChatCompletionChunk]{Ch: out, Err: errCh}
}

// CompletionNonStream 不支持。
func (a *RelaceApi) CompletionNonStream(ctx context.Context, body CompletionCreateParams) (*Completion, error) {
	return nil, errors.New("Relace provider does not support non-streaming completion.")
}

// CompletionStream 不支持。
func (a *RelaceApi) CompletionStream(ctx context.Context, body CompletionCreateParams) Stream[Completion] {
	return errorStream[Completion](errors.New("Relace provider does not support streaming completion."))
}

// FimStream 不支持。
func (a *RelaceApi) FimStream(ctx context.Context, body FimCreateParamsStreaming) Stream[ChatCompletionChunk] {
	return errorStream[ChatCompletionChunk](errors.New("Relace provider does not support streaming FIM completion."))
}

// Embed 不支持。
func (a *RelaceApi) Embed(ctx context.Context, body EmbeddingCreateParams) (*CreateEmbeddingResponse, error) {
	return nil, errors.New("Relace provider does not support embeddings.")
}

// Rerank 不支持。
func (a *RelaceApi) Rerank(ctx context.Context, body RerankCreateParams) (*CreateRerankResponse, error) {
	return nil, errors.New("Relace provider does not support reranking.")
}

// List 不支持。
func (a *RelaceApi) List(ctx context.Context) ([]Model, error) {
	return nil, errors.New("Relace provider does not support model listing.")
}
