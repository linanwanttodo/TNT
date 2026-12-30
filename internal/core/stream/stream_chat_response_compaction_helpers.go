// 压缩辅助入口：请求前自动压缩、工具执行后溢出校验与强制压缩、正常 80% 阈值检查。
//
// 来源：core/stream/streamChatResponse.compactionHelpers.ts
package stream

import (
	"context"
	"errors"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// CompactionHelperOptions 是压缩辅助函数的共同选项。
type CompactionHelperOptions struct {
	Model         schemas.ModelConfig
	LlmAPI        apis.BaseLlmApi
	IsCompacting  bool
	IsHeadless    bool
	Callbacks     *StreamCallbacks
	SystemMessage string
	Tools         []utils.ChatCompletionTool
	// Force 不等估算同意就压缩（provider 拒绝或工具结果撑爆本地上限）。
	Force bool
	// Abort 是轮次中止信号：停止会连摘要调用一起取消。
	Abort context.Context
}

// CompactionHelperResult 是一次压缩尝试的结果。
type CompactionHelperResult struct {
	// ReductionRatio 是移除的历史条目比例（仅压缩发生时存在）。
	ReductionRatio *float64
	ChatHistory    []core.ChatHistoryItem
	WasCompacted   bool
	// Summarized 表示真的跑了摘要调用；原地裁剪不花模型调用，不该计入熔断。
	Summarized bool
	// Abandoned 表示摘要跑了但历史没缩短，保留了原对话。
	Abandoned bool
}

// measureCompactionReduction 返回压缩移除的历史条目比例；历史未缩短返回 nil。
// 按条目数而非 token 比较，因为压缩时再跑一次分词不值得。
func measureCompactionReduction(before []core.ChatHistoryItem, after []core.ChatHistoryItem) *float64 {
	if len(after) >= len(before) || len(before) == 0 {
		return nil
	}
	ratio := float64(len(before)-len(after)) / float64(len(before))
	return &ratio
}

func compactionServiceHistory(ctx context.Context) (engine.ChatHistoryPort, bool) {
	services, ok := engine.TryEngineServices(ctx)
	if !ok || services.ChatHistory == nil || !services.ChatHistory.IsReady() {
		return nil, false
	}
	return services.ChatHistory, true
}

// HandlePreApiCompaction 在请求前按需自动压缩。
func HandlePreApiCompaction(ctx context.Context, chatHistory []core.ChatHistoryItem, options CompactionHelperOptions) (CompactionHelperResult, error) {
	if options.IsCompacting {
		return CompactionHelperResult{ChatHistory: chatHistory, WasCompacted: false}, nil
	}

	// 先于任何 token 计算：缓存过期后到达的请求为旧工具结果付全价，先清理它们的大块。
	// 这是最便宜的缩减且不改变对话形状。
	if compaction.IsCacheCold(nowMs(), options.Model.Provider, options.Model.Model) {
		micro := compaction.MicroCompactHistory(chatHistory)
		if micro.ClearedResults > 0 {
			coreutil.SessionLog.Info("Micro-compacted after a cache gap", map[string]any{
				"clearedResults": micro.ClearedResults,
				"droppedChars":   micro.DroppedChars,
				"gapMs":          compaction.CacheGapMs(options.Model.Provider, options.Model.Model),
			})
			if svc, ok := compactionServiceHistory(ctx); ok {
				svc.SetHistory(micro.History)
				chatHistory = svc.GetHistory()
			} else {
				chatHistory = micro.History
			}
		}
	}

	autoOptions := AutoCompactionOptions{
		IsHeadless: options.IsHeadless,
		Callbacks: &AutoCompactionCallbacks{
			OnSystemMessage: nil,
		},
		SystemMessage: &options.SystemMessage,
		Tools:         options.Tools,
		Force:         options.Force,
		Abort:         options.Abort,
	}
	if options.Callbacks != nil {
		autoOptions.Callbacks.OnSystemMessage = options.Callbacks.OnSystemMessage
	}
	result := HandleAutoCompaction(ctx, chatHistory, options.Model, options.LlmAPI, autoOptions)

	if result.WasCompacted {
		coreutil.SessionLog.Debug("Pre-API compaction occurred, updating chat history")
		reductionRatio := measureCompactionReduction(chatHistory, result.ChatHistory)
		if svc, ok := compactionServiceHistory(ctx); ok {
			svc.SetHistory(result.ChatHistory)
			return CompactionHelperResult{
				ChatHistory:    svc.GetHistory(),
				WasCompacted:   true,
				Summarized:     result.Summarized,
				ReductionRatio: reductionRatio,
				Abandoned:      result.Abandoned,
			}, nil
		}
		return CompactionHelperResult{
			ChatHistory:    append([]core.ChatHistoryItem{}, result.ChatHistory...),
			WasCompacted:   true,
			Summarized:     result.Summarized,
			ReductionRatio: reductionRatio,
			Abandoned:      result.Abandoned,
		}, nil
	}

	return CompactionHelperResult{
		ChatHistory:  chatHistory,
		WasCompacted: false,
		Summarized:   false,
		Abandoned:    result.Abandoned,
	}, nil
}

// HandlePostToolValidation 校验并处理工具执行后的上下文溢出。
func HandlePostToolValidation(ctx context.Context, toolCalls []ToolCall, chatHistory []core.ChatHistoryItem, options CompactionHelperOptions) (CompactionHelperResult, error) {
	if len(toolCalls) == 0 {
		return CompactionHelperResult{ChatHistory: chatHistory, WasCompacted: false}, nil
	}
	svc, serviceReady := compactionServiceHistory(ctx)
	if serviceReady {
		chatHistory = svc.GetHistory()
	}

	const safetyBuffer = 100
	utilsModel := modelConfigToUtils(options.Model)
	postToolValidation := utils.ValidateContextLength(utils.ValidateContextLengthParams{
		ChatHistory:   chatHistory,
		Model:         utilsModel,
		SafetyBuffer:  safetyBuffer,
		SystemMessage: options.SystemMessage,
		Tools:         options.Tools,
	})

	// 工具结果把上下文推爆时，无视阈值强制压缩
	if !postToolValidation.IsValid {
		coreutil.SessionLog.Warn("Tool execution caused context overflow, forcing compaction", map[string]any{
			"inputTokens":  postToolValidation.InputTokens,
			"contextLimit": postToolValidation.ContextLimit,
		})
		autoOptions := AutoCompactionOptions{
			IsHeadless:    options.IsHeadless,
			Callbacks:     &AutoCompactionCallbacks{},
			SystemMessage: &options.SystemMessage,
			Tools:         options.Tools,
			Force:         true,
			Abort:         options.Abort,
		}
		if options.Callbacks != nil {
			autoOptions.Callbacks.OnSystemMessage = options.Callbacks.OnSystemMessage
		}
		result := HandleAutoCompaction(ctx, chatHistory, options.Model, options.LlmAPI, autoOptions)
		if result.WasCompacted {
			reductionRatio := measureCompactionReduction(chatHistory, result.ChatHistory)
			if svc != nil {
				svc.SetHistory(result.ChatHistory)
				chatHistory = svc.GetHistory()
			} else {
				chatHistory = result.ChatHistory
			}
			postCompactionValidation := utils.ValidateContextLength(utils.ValidateContextLengthParams{
				ChatHistory:   chatHistory,
				Model:         utilsModel,
				SafetyBuffer:  safetyBuffer,
				SystemMessage: options.SystemMessage,
				Tools:         options.Tools,
			})
			if !postCompactionValidation.IsValid {
				coreutil.SessionLog.Error("Compaction failed to bring context under limit, stopping execution",
					"Compaction failed to bring context under limit", map[string]any{
						"inputTokens":  postCompactionValidation.InputTokens,
						"contextLimit": postCompactionValidation.ContextLimit,
					})
				return CompactionHelperResult{}, errors.New(i18n.T("stream.contextLimitAfterCompaction", map[string]any{
					"error": postCompactionValidation.Error,
				}))
			}
			coreutil.SessionLog.Info("Successfully compacted after tool overflow", map[string]any{
				"inputTokens":  postCompactionValidation.InputTokens,
				"contextLimit": postCompactionValidation.ContextLimit,
			})
			return CompactionHelperResult{
				ChatHistory:    chatHistory,
				WasCompacted:   true,
				Summarized:     result.Summarized,
				ReductionRatio: reductionRatio,
				Abandoned:      result.Abandoned,
			}, nil
		}
		// 压缩失败，无法继续
		coreutil.SessionLog.Error("Failed to compact history after tool execution overflow",
			"Failed to compact history after tool execution overflow", nil)
		return CompactionHelperResult{}, errors.New(i18n.T("stream.contextLimitCompactionFailed", nil))
	}

	return CompactionHelperResult{ChatHistory: chatHistory, WasCompacted: false, Summarized: false}, nil
}

// HandleNormalAutoCompaction 是正常（80% 阈值）自动压缩检查。
func HandleNormalAutoCompaction(ctx context.Context, chatHistory []core.ChatHistoryItem, shouldContinue bool, options CompactionHelperOptions) (CompactionHelperResult, error) {
	// 没有工具调用就结束的轮次同样会走到 80% 检查点：
	// 跳过会让长回答停在请求前阈值之下，下一次请求再付一次完整压缩。
	svc, serviceReady := compactionServiceHistory(ctx)
	if serviceReady {
		chatHistory = svc.GetHistory()
	}
	autoOptions := AutoCompactionOptions{
		IsHeadless:    options.IsHeadless,
		Callbacks:     &AutoCompactionCallbacks{},
		SystemMessage: &options.SystemMessage,
		Tools:         options.Tools,
		Abort:         options.Abort,
	}
	if options.Callbacks != nil {
		autoOptions.Callbacks.OnSystemMessage = options.Callbacks.OnSystemMessage
	}
	result := HandleAutoCompaction(ctx, chatHistory, options.Model, options.LlmAPI, autoOptions)
	if result.WasCompacted {
		reductionRatio := measureCompactionReduction(chatHistory, result.ChatHistory)
		if svc != nil {
			svc.SetHistory(result.ChatHistory)
			return CompactionHelperResult{
				ChatHistory:    svc.GetHistory(),
				WasCompacted:   true,
				Summarized:     result.Summarized,
				ReductionRatio: reductionRatio,
				Abandoned:      result.Abandoned,
			}, nil
		}
		return CompactionHelperResult{
			ChatHistory:    result.ChatHistory,
			WasCompacted:   true,
			Summarized:     result.Summarized,
			ReductionRatio: reductionRatio,
			Abandoned:      result.Abandoned,
		}, nil
	}
	return CompactionHelperResult{
		ChatHistory:  chatHistory,
		WasCompacted: false,
		Summarized:   false,
		Abandoned:    result.Abandoned,
	}, nil
}
