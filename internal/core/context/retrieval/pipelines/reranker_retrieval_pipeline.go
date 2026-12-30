// 重排检索管线：先召回再按重排模型打分截断到 nFinal。
//
// 来源：core/context/retrieval/pipelines/RerankerRetrievalPipeline.ts
package pipelines

import (
	"context"
	"errors"
	"sort"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// RerankerRetrievalPipeline 使用重排模型。
type RerankerRetrievalPipeline struct {
	*BaseRetrievalPipeline
}

// NewRerankerRetrievalPipeline 创建重排管线。
func NewRerankerRetrievalPipeline(options RetrievalPipelineOptions) *RerankerRetrievalPipeline {
	return &RerankerRetrievalPipeline{BaseRetrievalPipeline: NewBaseRetrievalPipeline(options)}
}

// retrieveInitial 召回各类候选并按目录过滤、去重。
func (p *RerankerRetrievalPipeline) retrieveInitial(ctx context.Context, args RetrievalPipelineRunArguments) ([]core.Chunk, error) {
	input := p.options.Input
	nRetrieve := p.options.NRetrieve
	filterDirectory := p.options.FilterDirectory
	config := p.options.Config

	retrievalResults := []core.Chunk{}

	ftsChunks, _ := p.retrieveFts(ctx, args, nRetrieve)

	var embeddingsChunks []core.Chunk
	if config.SelectedModelByRole["embed"] != nil {
		embeddings, retrieveErr := p.retrieveEmbeddings(ctx, input, nRetrieve)
		if retrieveErr != nil {
			util.Logger.Error(retrieveErr, "Error retrieving embeddings chunks:")
			embeddingsChunks = []core.Chunk{}
		} else {
			embeddingsChunks = embeddings
		}
	} else {
		embeddingsChunks = []core.Chunk{}
	}

	recentlyEditedFilesChunks, err := p.retrieveAndChunkRecentlyEditedFiles(ctx, nRetrieve)
	if err != nil {
		util.Logger.Error(err, "Error retrieving recently edited files chunks:")
		recentlyEditedFilesChunks = []core.Chunk{}
	}

	repoMapChunks, err := RequestFilesFromRepoMap(ctx, p.options.LLM, config, p.options.IDE, input, filterDirectory)
	if err != nil {
		util.Logger.Error(err, "Error retrieving repo map chunks:")
		repoMapChunks = []core.Chunk{}
	}

	experimental := config.Experimental
	if experimental != nil && experimental.CodebaseToolCallingOnly {
		toolBasedChunks, err := p.retrieveWithTools(ctx, input)
		if err != nil {
			util.Logger.Error(err, "Error retrieving tool based chunks:")
			toolBasedChunks = []core.Chunk{}
		}
		retrievalResults = append(retrievalResults, toolBasedChunks...)
	} else {
		retrievalResults = append(retrievalResults, recentlyEditedFilesChunks...)
		retrievalResults = append(retrievalResults, ftsChunks...)
		retrievalResults = append(retrievalResults, embeddingsChunks...)
		retrievalResults = append(retrievalResults, repoMapChunks...)
	}

	if filterDirectory != "" {
		filtered := make([]core.Chunk, 0, len(retrievalResults))
		for _, chunk := range retrievalResults {
			result, err := util.FindURIInDirs(chunk.Filepath, []string{filterDirectory})
			if err == nil && result.FoundInDir != nil {
				filtered = append(filtered, chunk)
			}
		}
		retrievalResults = filtered
	}

	return DeduplicateChunks(retrievalResults), nil
}

// rerank 用重排模型打分；失败时退化为原始顺序截断。
func (p *RerankerRetrievalPipeline) rerank(ctx context.Context, input string, chunks []core.Chunk) ([]core.Chunk, error) {
	rerankModel := p.options.Config.SelectedModelByRole["rerank"]
	if rerankModel == nil {
		return nil, errors.New("No reranker set up")
	}

	// 空内容 chunk 会让部分重排 API 失败，先剔除。
	nonEmpty := make([]core.Chunk, 0, len(chunks))
	for _, chunk := range chunks {
		if chunk.Content != "" {
			nonEmpty = append(nonEmpty, chunk)
		}
	}
	chunks = nonEmpty

	scores, err := rerankModel.Rerank(ctx, input, chunks)
	if err != nil {
		util.Logger.Warn("Failed to rerank retrieval results\n" + err.Error())
		return sliceChunks(chunks, p.options.NFinal), nil
	}

	indexes := make([]int, len(chunks))
	for i := range indexes {
		indexes[i] = i
	}
	// 按分数降序；同分保持原顺序（等价 JS 稳定排序，且用索引表避免 O(n²) 查找）。
	sort.SliceStable(indexes, func(i, j int) bool {
		return scores[indexes[i]] > scores[indexes[j]]
	})
	results := make([]core.Chunk, 0, len(indexes))
	for _, index := range indexes {
		results = append(results, chunks[index])
	}
	return sliceChunks(results, p.options.NFinal), nil
}

func sliceChunks(chunks []core.Chunk, limit int) []core.Chunk {
	if limit < 0 {
		limit = 0
	}
	if len(chunks) > limit {
		return chunks[:limit]
	}
	return chunks
}

// Run 执行召回与重排。
func (p *RerankerRetrievalPipeline) Run(ctx context.Context, args RetrievalPipelineRunArguments) ([]core.Chunk, error) {
	results, err := p.retrieveInitial(ctx, args)
	if err != nil {
		return nil, err
	}
	return p.rerank(ctx, args.Query, results)
}
