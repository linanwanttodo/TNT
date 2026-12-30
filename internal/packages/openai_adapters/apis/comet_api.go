// 本文件：CometAPI 适配器（OpenAI 兼容；模型列表失败时回退空列表）。
// 来源：packages/openai-adapters/src/apis/CometAPI.ts
package apis

import (
	"context"
	"fmt"
	"log"
)

const CometAPIBase = "https://api.cometapi.com/v1/"

// CometAPIApi 复用 OpenAI 适配器。
type CometAPIApi struct {
	*OpenAIApi
}

// NewCometAPIApi 构造 CometAPI 适配器。
func NewCometAPIApi(config LlmConfig) *CometAPIApi {
	if config.APIBase == "" {
		config.APIBase = CometAPIBase
	}
	config.Provider = "openai"
	return &CometAPIApi{OpenAIApi: NewOpenAIApi(config)}
}

// List 列出模型；失败时记录告警并返回空列表。
func (a *CometAPIApi) List(ctx context.Context) ([]Model, error) {
	models, err := a.OpenAIApi.List(ctx)
	if err != nil {
		log.Printf("CometAPI: Failed to fetch model list: %v", err)
		return []Model{}, nil
	}
	return models, nil
}

// Embed 向量化；失败时包装错误。
func (a *CometAPIApi) Embed(ctx context.Context, body EmbeddingCreateParams) (*CreateEmbeddingResponse, error) {
	result, err := a.OpenAIApi.Embed(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("CometAPI embeddings not supported: %w", err)
	}
	return result, nil
}

// Rerank 重排；失败时包装错误。
func (a *CometAPIApi) Rerank(ctx context.Context, body RerankCreateParams) (*CreateRerankResponse, error) {
	result, err := a.OpenAIApi.Rerank(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("CometAPI reranking not supported: %w", err)
	}
	return result, nil
}
