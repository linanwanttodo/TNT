// 本文件：Jina 适配器（向量化与重排；对话/补全未实现）。
// 来源：packages/openai-adapters/src/apis/Jina.ts
package apis

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
)

const defaultJinaAPIBase = "https://api.jina.ai/v1/"

// JinaApi 实现 BaseLlmApi。
type JinaApi struct {
	Config  LlmConfig
	APIBase string
}

// NewJinaApi 构造 Jina 适配器。
func NewJinaApi(config LlmConfig) *JinaApi {
	base := config.APIBase
	if base == "" {
		base = defaultJinaAPIBase
	}
	return &JinaApi{Config: config, APIBase: base}
}

var errNotImplemented = errors.New("Method not implemented.")

func (a *JinaApi) ChatCompletionNonStream(ctx context.Context, body ChatCompletionCreateParams) (*ChatCompletion, error) {
	return nil, errNotImplemented
}

func (a *JinaApi) ChatCompletionStream(ctx context.Context, body ChatCompletionCreateParams) Stream[ChatCompletionChunk] {
	return errorStream[ChatCompletionChunk](errNotImplemented)
}

func (a *JinaApi) CompletionNonStream(ctx context.Context, body CompletionCreateParams) (*Completion, error) {
	return nil, errNotImplemented
}

func (a *JinaApi) CompletionStream(ctx context.Context, body CompletionCreateParams) Stream[Completion] {
	return errorStream[Completion](errNotImplemented)
}

func (a *JinaApi) FimStream(ctx context.Context, body FimCreateParamsStreaming) Stream[ChatCompletionChunk] {
	return errorStream[ChatCompletionChunk](errNotImplemented)
}

func (a *JinaApi) endpoint(segment string) string {
	base := a.APIBase
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return base + segment
}

func (a *JinaApi) headers() map[string]string {
	return map[string]string{
		"Content-Type":  "application/json",
		"Accept":        "application/json",
		"x-api-key":     a.Config.APIKey,
		"Authorization": "Bearer " + a.Config.APIKey,
	}
}

// Embed 向量化并保持按 index 升序输出。
func (a *JinaApi) Embed(ctx context.Context, body EmbeddingCreateParams) (*CreateEmbeddingResponse, error) {
	payload := map[string]any{"model": body.Model, "input": body.Input}
	if body.Dimensions != nil {
		payload["dimensions"] = *body.Dimensions
	}
	if body.EncodingFormat != nil {
		payload["encoding_format"] = *body.EncodingFormat
	}
	resp, err := doRequest(ctx, http.MethodPost, a.endpoint("embeddings"), a.headers(), payload, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	data, err := decodeJSONResponse[struct {
		Model string `json:"model"`
		Data  []struct {
			Index     int       `json:"index"`
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
		Usage *EmbeddingUsage `json:"usage"`
	}](resp)
	if err != nil {
		return nil, err
	}
	items := data.Data
	sort.SliceStable(items, func(i, j int) bool { return items[i].Index < items[j].Index })
	vectors := make([][]float64, len(items))
	for i, item := range items {
		vectors[i] = item.Embedding
	}
	model := data.Model
	if model == "" {
		model = body.Model
	}
	return Embedding(EmbeddingOptions{Model: model, Data: vectors, Usage: data.Usage}), nil
}

// Rerank 重排。
func (a *JinaApi) Rerank(ctx context.Context, body RerankCreateParams) (*CreateRerankResponse, error) {
	resp, err := doRequest(ctx, http.MethodPost, a.endpoint("rerank"), a.headers(), body, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	data, err := decodeJSONResponse[struct {
		Model string `json:"model"`
		Data  []struct {
			Index          *int    `json:"index"`
			RelevanceScore float64 `json:"relevance_score"`
		} `json:"results"`
		Usage *RerankUsage `json:"usage"`
	}](resp)
	if err != nil {
		return nil, err
	}
	model := data.Model
	if model == "" {
		model = body.Model
	}
	usage := RerankUsage{}
	if data.Usage != nil {
		usage = *data.Usage
	}
	out := &CreateRerankResponse{Object: "list", Model: model, Usage: usage}
	for i, result := range data.Data {
		index := i
		if result.Index != nil {
			index = *result.Index
		}
		out.Data = append(out.Data, CreateRerankItem{Index: index, RelevanceScore: result.RelevanceScore})
	}
	return out, nil
}

// List 未实现。
func (a *JinaApi) List(ctx context.Context) ([]Model, error) {
	return nil, errNotImplemented
}
