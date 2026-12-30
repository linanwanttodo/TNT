// 无重排检索管线：按权重合并最近编辑、全文、向量与仓库地图结果。
//
// 来源：core/context/retrieval/pipelines/NoRerankerRetrievalPipeline.ts
package pipelines

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// NoRerankerRetrievalPipeline 不使用重排模型。
type NoRerankerRetrievalPipeline struct {
	*BaseRetrievalPipeline
}

// NewNoRerankerRetrievalPipeline 创建无重排管线。
func NewNoRerankerRetrievalPipeline(options RetrievalPipelineOptions) *NoRerankerRetrievalPipeline {
	return &NoRerankerRetrievalPipeline{BaseRetrievalPipeline: NewBaseRetrievalPipeline(options)}
}

// Run 按 1/4 最近编辑、1/4 全文、1/2 向量的权重分配合并。
func (p *NoRerankerRetrievalPipeline) Run(ctx context.Context, args RetrievalPipelineRunArguments) ([]core.Chunk, error) {
	input := p.options.Input
	nFinal := p.options.NFinal
	filterDirectory := p.options.FilterDirectory
	config := p.options.Config

	recentlyEditedNFinal := int(float64(nFinal) * 0.25)
	ftsNFinal := int(float64(nFinal) * 0.25)
	embeddingsNFinal := nFinal - recentlyEditedNFinal - ftsNFinal

	retrievalResults := []core.Chunk{}

	ftsChunks, _ := p.retrieveFts(ctx, args, ftsNFinal)

	var embeddingsChunks []core.Chunk
	if config.SelectedModelByRole["embed"] != nil {
		embeddings, retrieveErr := p.retrieveEmbeddings(ctx, input, embeddingsNFinal)
		if retrieveErr != nil {
			util.Logger.Error(retrieveErr, "Error retrieving embeddings:")
			embeddingsChunks = []core.Chunk{}
		} else {
			embeddingsChunks = embeddings
		}
	} else {
		embeddingsChunks = []core.Chunk{}
	}

	recentlyEditedFilesChunks, err := p.retrieveAndChunkRecentlyEditedFiles(ctx, recentlyEditedNFinal)
	if err != nil {
		util.Logger.Error(err, "Error retrieving recently edited files:")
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
		// 各检索方法未遵守 filterDirectory 时在此兜底过滤。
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
