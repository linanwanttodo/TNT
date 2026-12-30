// 手动压缩入口：用一个压缩引擎把历史压缩后交给调用方的 commit 回调，
// 各个界面（终端行、JSON 记录、SSE 通知）自行决定如何汇报。
//
// 来源：extensions/cli/src/compaction/manual.ts
package compaction

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	corecompaction "github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// ManualCompactionResult 是一次手动压缩的结果摘要。
type ManualCompactionResult struct {
	CompactionIndex int `json:"compactionIndex"`
	// HistoryLength 是调用方 commit 安装的历史长度。
	HistoryLength int `json:"historyLength"`
	// Abandoned 表示摘要没有缩短历史，原历史被保留；只在该路径上出现。
	Abandoned bool `json:"abandoned,omitempty"`
}

// ManualCompactionOptions 是手动压缩的可选参数。
type ManualCompactionOptions struct {
	// Instructions 是 `/compact <instructions>` 传给摘要提示词的指令。
	Instructions string
}

// CompactHistoryOnce 通过引擎摘要器压缩一次历史，并交给 commit 安装。
func CompactHistoryOnce(
	history []core.ChatHistoryItem,
	model utils.ModelConfig,
	llmApi apis.BaseLlmApi,
	commit func(compacted []core.ChatHistoryItem, compactionIndex int),
	options *ManualCompactionOptions,
) (*ManualCompactionResult, error) {
	instructions := ""
	if options != nil {
		instructions = options.Instructions
	}
	result, err := corecompaction.CompactChatHistory(history, model, llmApi, &corecompaction.CompactionOptions{
		Instructions: instructions,
		Summarize: func(ctx context.Context, request corecompaction.SummaryRequest) (string, error) {
			return stream.SummarizeWithEngine(ctx, request)
		},
	})
	if err != nil {
		return nil, err
	}

	commit(result.CompactedHistory, result.CompactionIndex)
	return &ManualCompactionResult{
		CompactionIndex: result.CompactionIndex,
		HistoryLength:   len(result.CompactedHistory),
		Abandoned:       result.Abandoned,
	}, nil
}
