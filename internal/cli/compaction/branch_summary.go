// 分支摘要：会话切换到另一条分支时，把被留下的分支压缩成一条普通助手历史，
// 使其中学到的东西继续出现在后续请求里。
//
// 来源：extensions/cli/src/compaction/branchSummary.ts
package compaction

import (
	"context"
	"errors"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	corecompaction "github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// BRANCH_SUMMARY_PREAMBLE 是放在摘要正文前的一句说明，让模型知道下文描述的是哪条分支。
const BRANCH_SUMMARY_PREAMBLE = "The user explored another branch of this session before returning here. " +
	"Summary of that branch:\n\n"

const branchSummaryIntro = "The conversation is moving to a different entry of the session tree. The " +
	"turns above are a branch it is leaving; that branch stays on disk but will " +
	"no longer be part of the conversation."

// BranchSummaryPrompt 复用压缩简报的结构，并说明上文即将被留下的分支。
func BranchSummaryPrompt() string {
	return branchSummaryIntro + "\n\n" + coreutil.CompactionPrompt
}

// BranchSummaryRequest 是一条待总结分支的全部入参。
type BranchSummaryRequest struct {
	// Items 是被留下的分支条目，最旧的在前。
	Items []core.ChatHistoryItem
	Model utils.ModelConfig
	// LlmApi 仅原样交给摘要器，nil 表示调用方不需要真实请求。
	LlmApi apis.BaseLlmApi
	// Summarize 与压缩共用同一摘要器。
	Summarize corecompaction.SummarizeHistory
	// Context 可取消正在进行的摘要请求。
	Context context.Context
}

// SummarizeBranch 为一条被留下的分支生成摘要文本。
// 分支长度可能超过摘要器窗口，最早轮次按压缩同一预算丢弃，保证一次请求完成。
func SummarizeBranch(request BranchSummaryRequest) (string, error) {
	ctx := request.Context
	if ctx == nil {
		ctx = context.Background()
	}
	prompt := BranchSummaryPrompt()
	budget := utils.GetModelContextLimit(request.Model, nil) - utils.GetModelMaxTokens(request.Model, nil)

	history := append([]core.ChatHistoryItem{}, request.Items...)
	summaryRequest := corecompaction.BuildSummaryRequest(history, prompt).History
	for utils.CountChatHistoryTokens(summaryRequest, request.Model) > budget {
		pruned := corecompaction.DropOldestHistoryTurn(history)
		if len(pruned) == len(history) {
			return "", errors.New(i18n.T("compaction.exceedsBudget", nil))
		}
		history = pruned
		summaryRequest = corecompaction.BuildSummaryRequest(history, prompt).History
	}

	content, err := request.Summarize(ctx, corecompaction.SummaryRequest{
		History: summaryRequest,
		Model:   request.Model,
		LlmApi:  request.LlmApi,
		Context: ctx,
		Callbacks: corecompaction.SummaryCallbacks{
			OnContent:         func(string) {},
			OnContentComplete: func() {},
		},
	})
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(content) == "" {
		return "", errors.New(i18n.T("compaction.summaryEmpty", nil))
	}
	return content, nil
}

// BranchSummaryItem 返回承载分支摘要的历史条目，放在会话树的新位置。
func BranchSummaryItem(content string) core.ChatHistoryItem {
	return core.ChatHistoryItem{
		Message: core.ChatMessage{
			Role:    "assistant",
			Content: BRANCH_SUMMARY_PREAMBLE + strings.TrimSpace(content),
		},
		ContextItems: []core.ContextItemWithID{},
	}
}

// CarryBranchSummary 总结一条被留下的分支，并返回承载摘要的历史条目。
func CarryBranchSummary(request BranchSummaryRequest) (core.ChatHistoryItem, error) {
	content, err := SummarizeBranch(request)
	if err != nil {
		return core.ChatHistoryItem{}, err
	}
	return BranchSummaryItem(content), nil
}
