// 手动与自动压缩的 TUI 包装：启动压缩状态显示、触发 PreCompact hook、
// 调用 core 压缩并把结果写回聊天历史与会话。
//
// 来源：extensions/cli/src/ui/hooks/useChat.compaction.ts
package hooks

import (
	"context"
	"errors"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/hooks"
	corei18n "github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// ChatHistoryUpdater 对应 TS 的 React.Dispatch<React.SetStateAction<ChatHistoryItem[]>>。
type ChatHistoryUpdater func(updater func(prev []core.ChatHistoryItem) []core.ChatHistoryItem)

// SetChatHistory 是更新聊天历史的函数（TS setChatHistory 的 Go 形态）。
type SetChatHistory func(updater func(prev []core.ChatHistoryItem) []core.ChatHistoryItem)

// SetChatHistoryValue 用固定值更新历史（对应 TS 直接传值）。
func (set SetChatHistory) Value(history []core.ChatHistoryItem) {
	if set == nil {
		return
	}
	set(func([]core.ChatHistoryItem) []core.ChatHistoryItem { return history })
}

// HandleCompactCommandOptions 是手动压缩命令的参数。
type HandleCompactCommandOptions struct {
	ChatHistory                  []core.ChatHistoryItem
	Model                        *schemas.ModelConfig
	LlmApi                       apis.BaseLlmApi
	SetChatHistory               SetChatHistory
	SetCompactionIndex           func(index *int)
	CurrentSession               core.Session
	SetCurrentSession            func(session core.Session)
	SetIsCompacting              func(value bool)
	SetCompactionStartTime       func(value *int64)
	SetCompactionAbortController func(controller *InterruptController)
}

func modelConfigToUtilsModel(model *schemas.ModelConfig) utils.ModelConfig {
	if model == nil {
		return utils.ModelConfig{}
	}
	out := utils.ModelConfig{
		Name:          model.Name,
		Model:         model.Model,
		Provider:      model.Provider,
		ContextLength: model.ContextLength,
		MaxTokens:     model.MaxTokens,
	}
	if model.DefaultCompletionOptions != nil {
		out.DefaultCompletionOptions = &utils.ModelCompletionOptions{
			ContextLength: model.DefaultCompletionOptions.ContextLength,
			MaxTokens:     model.DefaultCompletionOptions.MaxTokens,
		}
	}
	return out
}

// appendSystemItem 往历史尾部追加一条系统消息。
func appendSystemItem(content string) func(prev []core.ChatHistoryItem) []core.ChatHistoryItem {
	return func(prev []core.ChatHistoryItem) []core.ChatHistoryItem {
		next := make([]core.ChatHistoryItem, 0, len(prev)+1)
		next = append(next, prev...)
		next = append(next, core.ChatHistoryItem{
			Message:      core.ChatMessage{Role: "system", Content: content},
			ContextItems: []core.ContextItemWithID{},
		})
		return next
	}
}

// HandleCompactCommand 处理 /compact 命令。
func HandleCompactCommand(options HandleCompactCommandOptions) {
	// 为取消支持创建控制器。压缩显示从此刻开始，而不是 hook 之后：
	// Esc 以它为前提，且 hook 期间的停止必须能到达这个控制器。
	compactionController, ctx := NewInterruptController()
	if options.SetCompactionAbortController != nil {
		options.SetCompactionAbortController(compactionController)
	}
	if options.SetIsCompacting != nil {
		options.SetIsCompacting(true)
	}
	if options.SetCompactionStartTime != nil {
		now := time.Now().UnixMilli()
		options.SetCompactionStartTime(&now)
	}

	preCompact := hooks.FirePreCompact(ctx, "manual", nil)
	if preCompact.Blocked {
		if options.SetIsCompacting != nil {
			options.SetIsCompacting(false)
		}
		if options.SetCompactionStartTime != nil {
			options.SetCompactionStartTime(nil)
		}
		if options.SetCompactionAbortController != nil {
			options.SetCompactionAbortController(nil)
		}
		reason := preCompact.BlockReason
		if reason == "" {
			reason = corei18n.T("uiHooks.blockedByPreCompactHook", nil)
		}
		// hook 自己的原话，不是界面文案：原因是 hook 给的。
		if options.SetChatHistory != nil {
			options.SetChatHistory(appendSystemItem(reason))
		}
		return
	}

	defer func() {
		if options.SetIsCompacting != nil {
			options.SetIsCompacting(false)
		}
		if options.SetCompactionStartTime != nil {
			options.SetCompactionStartTime(nil)
		}
		if options.SetCompactionAbortController != nil {
			options.SetCompactionAbortController(nil)
		}
	}()

	if compactionController.Aborted() {
		if options.SetChatHistory != nil {
			options.SetChatHistory(appendSystemItem(corei18n.T("compaction.cancelled", nil)))
		}
		return
	}

	result, err := compaction.CompactChatHistory(
		options.ChatHistory,
		modelConfigToUtilsModel(options.Model),
		options.LlmApi,
		&compaction.CompactionOptions{
			Context:   ctx,
			Summarize: stream.SummarizeWithEngine,
		},
	)
	if err == nil && compactionController.Aborted() {
		return
	}

	if err == nil {
		if options.SetChatHistory != nil {
			options.SetChatHistory.Value(result.CompactedHistory)
		}
		if options.SetCompactionIndex != nil {
			index := result.CompactionIndex
			options.SetCompactionIndex(&index)
		}
		updatedSession := options.CurrentSession
		updatedSession.History = result.CompactedHistory
		session.UpdateSessionHistory(result.CompactedHistory)
		if options.SetCurrentSession != nil {
			options.SetCurrentSession(updatedSession)
		}
		if options.SetChatHistory != nil {
			options.SetChatHistory(appendSystemItem(corei18n.T("compaction.done", nil)))
		}
		return
	}

	if compactionController.Aborted() || errors.Is(err, context.Canceled) {
		util.Logger.Info("Manual compaction was cancelled by user")
		if options.SetChatHistory != nil {
			options.SetChatHistory(appendSystemItem(corei18n.T("compaction.cancelled", nil)))
		}
		return
	}
	util.Logger.Error("Compaction failed:", err)
	if options.SetChatHistory != nil {
		options.SetChatHistory(appendSystemItem(corei18n.T("compaction.failed", map[string]any{
			"error": utils.FormatError(err),
		})))
	}
}

// HandleAutoCompactionOptions 是自动压缩 TUI 包装的参数。
type HandleAutoCompactionOptions struct {
	ChatHistory        []core.ChatHistoryItem
	Model              *schemas.ModelConfig
	LlmApi             apis.BaseLlmApi
	CompactionIndex    *int
	SetChatHistory     SetChatHistory
	SetCompactionIndex func(index *int)
	AbortController    *InterruptController
}

// HandleAutoCompactionResult 是自动压缩包装的结果。
type HandleAutoCompactionResult struct {
	CurrentChatHistory     []core.ChatHistoryItem
	CurrentCompactionIndex *int
}

// HandleAutoCompaction 在接近上下文上限时触发自动压缩（委托 core 判断是否需要）。
func HandleAutoCompaction(options HandleAutoCompactionOptions) HandleAutoCompactionResult {
	ctx := context.Background()
	abort := ctx
	if options.AbortController != nil {
		abort = options.AbortController.Context()
	}

	model := schemas.ModelConfig{}
	if options.Model != nil {
		model = *options.Model
	}
	callbacks := &stream.AutoCompactionCallbacks{
		SetChatHistory: func(history []core.ChatHistoryItem) {
			if options.SetChatHistory != nil {
				options.SetChatHistory.Value(history)
			}
		},
		SetCompactionIndex: options.SetCompactionIndex,
	}

	result := stream.HandleAutoCompaction(ctx, options.ChatHistory, model, options.LlmApi, stream.AutoCompactionOptions{
		IsHeadless: false,
		Callbacks:  callbacks,
		Abort:      abort,
	})

	if !result.WasCompacted {
		return HandleAutoCompactionResult{
			CurrentChatHistory:     options.ChatHistory,
			CurrentCompactionIndex: options.CompactionIndex,
		}
	}
	return HandleAutoCompactionResult{
		CurrentChatHistory:     result.ChatHistory,
		CurrentCompactionIndex: result.CompactionIndex,
	}
}
