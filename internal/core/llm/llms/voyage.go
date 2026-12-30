// 文件用途：Voyage embeddings/reranker provider（默认 apiBase 与嵌入批大小，rerank 走 /rerank）。
// 来源：core/llm/llms/Voyage.ts
package llms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// Voyage 是 voyage provider 实例。
type Voyage struct {
	*OpenAI
}

type voyageRerankItem struct {
	Index          int     `json:"index"`
	RelevanceScore float64 `json:"relevance_score"`
	Document       string  `json:"document"`
}

type voyageRerankResponse struct {
	Data []voyageRerankItem `json:"data"`
}

// NewVoyage 创建 voyage provider。
func NewVoyage(options core.LLMOptions) *Voyage {
	defaults := core.LLMOptions{
		APIBase:               "https://api.voyageai.com/v1/",
		MaxEmbeddingBatchSize: 128,
	}
	o := NewOpenAIWithDefaults("voyage", defaults, options)
	v := &Voyage{OpenAI: o}
	v.RerankFn = v.rerank
	return v
}

func (v *Voyage) rerank(_ *OpenAI, ctx context.Context, query string, chunks []core.Chunk) ([]float64, error) {
	if query == "" || len(chunks) == 0 {
		return []float64{}, nil
	}
	urlStr := strings.TrimSuffix(v.APIBase, "/") + "/rerank"
	documents := make([]string, len(chunks))
	for i, chunk := range chunks {
		documents[i] = chunk.Content
	}
	model := v.Model
	if model == "" {
		model = "rerank-2"
	}
	body, _ := json.Marshal(map[string]any{
		"query":     query,
		"documents": documents,
		"model":     model,
	})
	headers := map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + v.APIKey,
	}
	resp, err := v.fetch(ctx, http.MethodPost, urlStr, headers, body)
	if err != nil {
		return nil, fmt.Errorf("VoyageReranker API error: %w", err)
	}
	defer resp.Body.Close()

	var parsed voyageRerankResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	if parsed.Data == nil {
		return nil, errors.New("VoyageReranker API error: invalid response")
	}
	sort.SliceStable(parsed.Data, func(i, j int) bool {
		return parsed.Data[i].Index < parsed.Data[j].Index
	})
	scores := make([]float64, len(parsed.Data))
	for i, result := range parsed.Data {
		scores[i] = result.RelevanceScore
	}
	return scores, nil
}
