// 混合检索：合并全文 BM25 与向量余弦分，按配置权重排序；向量不可用时降级为纯全文。
package indexing

import (
	"context"
	"fmt"
	"sort"

	"github.com/linanwanttodo/TNT/internal/core"
)

// SearchWeights 是全文与向量在合并打分中的权重。
type SearchWeights struct {
	BM25   float64
	Cosine float64
}

// DefaultSearchWeights 是默认的 BM25/余弦权重。
var DefaultSearchWeights = SearchWeights{BM25: 0.6, Cosine: 0.4}

// HybridHit 是合并排序后的一条命中，两个分量都已归一化到 0..1。
type HybridHit struct {
	Chunk       core.Chunk
	BM25Score   float64
	CosineScore float64
	Score       float64
}

// HybridSearchResult 是混合检索结果；降级时 FTSOnly 为 true 并给出原因。
type HybridSearchResult struct {
	Hits           []HybridHit
	FTSOnly        bool
	DegradedReason string
}

// HybridSearcher 组合全文索引与向量索引做加权合并。
type HybridSearcher struct {
	FullText *FullTextSearchCodebaseIndex
	Vector   *LanceDbIndex
	Weights  SearchWeights
}

// Search 同时查询全文与向量索引，按权重合并打分并取前 N 条。
func (h *HybridSearcher) Search(ctx context.Context, config RetrieveConfig) (HybridSearchResult, error) {
	if config.N <= 0 {
		config.N = 10
	}
	weights := h.Weights
	if weights.BM25 == 0 && weights.Cosine == 0 {
		weights = DefaultSearchWeights
	}
	result := HybridSearchResult{}

	ftsIndex := h.FullText
	if ftsIndex == nil {
		ftsIndex = NewFullTextSearchCodebaseIndex()
	}
	ftsHits, err := ftsIndex.RetrieveScored(ctx, config)
	if err != nil {
		return result, err
	}

	var vectorHits []VectorHit
	if h.Vector == nil || h.Vector.embeddingsProvider == nil {
		result.FTSOnly = true
		result.DegradedReason = "no embedding model configured"
	} else {
		hits, err := h.Vector.RetrieveScored(ctx, config.Text, config.N, config.Tags, config.Directory)
		if err != nil {
			result.FTSOnly = true
			result.DegradedReason = fmt.Sprintf("embedding unavailable: %v", err)
		} else {
			vectorHits = hits
		}
	}

	type fusedHit struct {
		hit HybridHit
	}
	byKey := map[string]*fusedHit{}
	order := []string{}
	keyOf := func(chunk core.Chunk) string {
		return fmt.Sprintf("%s:%d:%d", chunk.Filepath, chunk.StartLine, chunk.EndLine)
	}
	entryFor := func(chunk core.Chunk) *fusedHit {
		key := keyOf(chunk)
		entry, ok := byKey[key]
		if !ok {
			entry = &fusedHit{hit: HybridHit{Chunk: chunk}}
			byKey[key] = entry
			order = append(order, key)
		}
		return entry
	}

	maxBM25 := 0.0
	for _, hit := range ftsHits {
		raw := -hit.BM25Rank
		if raw > maxBM25 {
			maxBM25 = raw
		}
	}
	maxCosine := 0.0
	for _, hit := range vectorHits {
		if hit.Cosine > maxCosine {
			maxCosine = hit.Cosine
		}
	}
	for _, hit := range ftsHits {
		raw := -hit.BM25Rank
		if raw < 0 {
			raw = 0
		}
		normalized := 0.0
		if maxBM25 > 0 {
			normalized = raw / maxBM25
		}
		entry := entryFor(hit.Chunk)
		entry.hit.BM25Score = normalized
	}
	for _, hit := range vectorHits {
		normalized := 0.0
		if hit.Cosine > 0 {
			if maxCosine > 0 {
				normalized = hit.Cosine / maxCosine
			}
		}
		entry := entryFor(hit.Chunk)
		entry.hit.CosineScore = normalized
	}

	hits := make([]HybridHit, 0, len(order))
	for _, key := range order {
		entry := byKey[key]
		entry.hit.Score = weights.BM25*entry.hit.BM25Score + weights.Cosine*entry.hit.CosineScore
		hits = append(hits, entry.hit)
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	if len(hits) > config.N {
		hits = hits[:config.N]
	}
	result.Hits = hits
	return result, nil
}
