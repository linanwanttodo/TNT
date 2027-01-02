// 统一的自动压缩处理器（流式/TUI/headless）：阈值判断、PreCompact hook、后台摘要准备与
// 触发时切换、熔断与无进展计数、摘要调用与历史替换。
//
// 来源：core/stream/streamChatResponse.autoCompaction.ts
package stream

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/cache"
	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// AutoCompactionCallbacks 是自动压缩过程对界面的回调。
type AutoCompactionCallbacks struct {
	// OnSystemMessage 展示压缩进度/错误文本。
	OnSystemMessage func(message string)
	// SetChatHistory / SetCompactionIndex / SetMessages 是 TUI 模式的状态更新器。
	SetChatHistory     func(history []core.ChatHistoryItem)
	SetCompactionIndex func(index *int)
	SetMessages        func(updater func(prev []core.ChatHistoryItem) []core.ChatHistoryItem)
}

// AutoCompactionOptions 是 HandleAutoCompaction 的选项。
type AutoCompactionOptions struct {
	Format any
	// Abort 是调用方的中断信号：按 ESC 后摘要不能背后完成并偷偷换掉历史。
	Abort         context.Context
	Callbacks     *AutoCompactionCallbacks
	SystemMessage *string
	Tools         []utils.ChatCompletionTool
	IsHeadless    bool
	// Force 不等阈值直接摘要（provider 因长度拒绝等外部证据）。
	Force bool
}

// AutoCompactionResult 是自动压缩的结果。
type AutoCompactionResult struct {
	ChatHistory     []core.ChatHistoryItem
	CompactionIndex *int
	WasCompacted    bool
	Summarized      bool
	// Abandoned 表示摘要跑了但没缩短历史，原历史被保留。
	Abandoned bool
}

// FirePreCompactHook 触发 PreCompact hook；blocked 时拒绝摘要。
var FirePreCompactHook = func(ctx context.Context, trigger string, sessionID any) engine.HookEventResult {
	if !compaction.CompactionLifecycleHooksEnabled() {
		return engine.HookEventResult{}
	}
	result := hooks.FirePreCompact(ctx, trigger, nil)
	return engine.HookEventResult{
		Blocked:           result.Blocked,
		BlockReason:       result.BlockReason,
		AdditionalContext: result.AdditionalContext,
	}
}

var (
	compactionStateMu        sync.Mutex
	compactionStateBySession = map[any]coreutil.AutoCompactionState{}
)

// asyncCompaction 是按会话保存的后台摘要准备。
var asyncCompaction = compaction.NewAsyncCompactionManager()

func currentEngineSession(ctx context.Context) engine.SessionPort {
	if services, ok := engine.TryEngineServices(ctx); ok {
		return services.Session
	}
	return nil
}

func sessionHistory(ctx context.Context, session engine.SessionPort) []core.ChatHistoryItem {
	if session != nil {
		return session.Current().History
	}
	if services, ok := engine.TryEngineServices(ctx); ok && services.ChatHistory != nil {
		return services.ChatHistory.GetHistory()
	}
	return nil
}

func engineHistoryGeneration(ctx context.Context) int {
	if session := currentEngineSession(ctx); session != nil {
		return session.HistoryGeneration()
	}
	return 0
}

func replaceEngineHistoryIfGeneration(ctx context.Context, generation int, history []core.ChatHistoryItem) bool {
	if session := currentEngineSession(ctx); session != nil {
		return session.ReplaceHistoryIfGeneration(generation, history)
	}
	if services, ok := engine.TryEngineServices(ctx); ok && services.ChatHistory != nil && services.ChatHistory.IsReady() {
		services.ChatHistory.SetHistory(history)
		return true
	}
	return false
}

func enginePromptCacheKey(ctx context.Context) *string {
	if session := currentEngineSession(ctx); session != nil {
		if key := session.PromptCacheKey(); key != "" {
			return &key
		}
	}
	return cache.CurrentPromptCacheKey()
}

func getCompactionState(session any) coreutil.AutoCompactionState {
	compactionStateMu.Lock()
	defer compactionStateMu.Unlock()
	state, ok := compactionStateBySession[session]
	if !ok {
		state = coreutil.NewAutoCompactionState()
	}
	return state
}

func setCompactionState(session any, state coreutil.AutoCompactionState) {
	compactionStateMu.Lock()
	compactionStateBySession[session] = state
	compactionStateMu.Unlock()
}

// GetAsyncCompactionStatus 返回后台摘要准备状态。
func GetAsyncCompactionStatus(ctx context.Context) compaction.AsyncCompactionInfo {
	return asyncCompaction.Status(currentEngineSession(ctx))
}

// CancelAsyncCompaction 取消后台摘要准备（停止键连摘要也取消）。
func CancelAsyncCompaction(ctx context.Context) bool {
	return asyncCompaction.Cancel(currentEngineSession(ctx))
}

func prepareRatio() float64 {
	if env := os.Getenv("TNT_COMPACT_PREPARE_RATIO"); strings.TrimSpace(env) != "" {
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(env), 64); err == nil && parsed >= 0 && parsed < 1 {
			return parsed
		}
	}
	if ratio := compaction.GetCompactionSettingsOverrides().PrepareRatio; ratio != nil {
		return *ratio
	}
	return 0.7
}

func prepareTimeoutMs() int {
	if env := os.Getenv("TNT_COMPACT_PREPARE_TIMEOUT_MS"); strings.TrimSpace(env) != "" {
		if parsed, err := strconv.Atoi(strings.TrimSpace(env)); err == nil && parsed > 0 {
			return parsed
		}
	}
	if timeout := compaction.GetCompactionSettingsOverrides().PrepareTimeoutMs; timeout != nil {
		return *timeout
	}
	return 180_000
}

func resolveSystemMessageTokens(ctx context.Context, provided *string, model schemas.ModelConfig) int {
	resolved := ""
	if provided != nil {
		resolved = *provided
	} else if services, ok := engine.TryEngineServices(ctx); ok && services.SystemMessage != nil && services.ToolPermissions != nil {
		mode := services.ToolPermissions.GetState().CurrentMode
		if text, err := services.SystemMessage.GetSystemMessage(string(mode)); err == nil {
			resolved = text
		}
	}
	utilsModel := modelConfigToUtils(model)
	return utils.CountChatHistoryItemTokens(core.ChatHistoryItem{
		Message: core.ChatMessage{Role: "system", Content: resolved},
	}, utilsModel)
}

func notifyCompactionStart(message string, isHeadless bool, callbacks *AutoCompactionCallbacks) {
	if isHeadless {
		return
	}
	if callbacks != nil && callbacks.OnSystemMessage != nil {
		callbacks.OnSystemMessage(message)
	}
}

func handleCompactionSuccess(result AutoCompactionResult, isHeadless bool, callbacks *AutoCompactionCallbacks) {
	if isHeadless {
		return
	}
	const successMessage = "Chat history auto-compacted successfully."
	if callbacks != nil && callbacks.OnSystemMessage != nil {
		callbacks.OnSystemMessage(successMessage)
		return
	}
	if callbacks != nil && callbacks.SetMessages != nil && callbacks.SetChatHistory != nil && callbacks.SetCompactionIndex != nil {
		callbacks.SetChatHistory(result.ChatHistory)
		callbacks.SetCompactionIndex(result.CompactionIndex)
		callbacks.SetMessages(func(prev []core.ChatHistoryItem) []core.ChatHistoryItem {
			return append(append([]core.ChatHistoryItem{}, prev...), core.ChatHistoryItem{
				Message: core.ChatMessage{Role: "system", Content: successMessage},
			})
		})
	}
}

func handleCompactionError(err error, isHeadless bool, callbacks *AutoCompactionCallbacks) {
	errorMessage := "Auto-compaction error: " + utils.FormatError(err)
	coreutil.SessionLog.Error(errorMessage, err)
	if isHeadless {
		return
	}
	warningMessage := "Warning: " + errorMessage + ". Continuing without compaction..."
	if callbacks != nil && callbacks.OnSystemMessage != nil {
		callbacks.OnSystemMessage(warningMessage)
		return
	}
	if callbacks != nil && callbacks.SetMessages != nil {
		callbacks.SetMessages(func(prev []core.ChatHistoryItem) []core.ChatHistoryItem {
			return append(append([]core.ChatHistoryItem{}, prev...), core.ChatHistoryItem{
				Message: core.ChatMessage{Role: "system", Content: warningMessage},
			})
		})
	}
}

// compactionRestoreOptions 给出压缩后上下文恢复的会话与工作区（plan 文件按会话定位），
// 带上当前仍在运行的子 agent 摘要、已落盘的大输出索引与 PreCompact hook 的状态说明。
func compactionRestoreOptions(ctx context.Context, session engine.SessionPort, extraContext string) *compaction.RestoreOptions {
	sessionID := ""
	if session != nil {
		sessionID = session.SessionID()
	} else {
		sessionID = engine.TryCurrentEngineSessionID(ctx)
	}
	options := &compaction.RestoreOptions{
		SessionID:    sessionID,
		Root:         coreutil.WorkspaceRoot(ctx),
		ExtraContext: extraContext,
	}
	runs := subagent.LiveSubagentRuns()
	options.LiveSubagents = &compaction.RestoreAgentRuns{
		Count:     runs.Count,
		ByType:    runs.ByType,
		LongestMs: runs.LongestMs,
	}
	if cache := tools.CurrentSessionToolResultCache(); cache != nil {
		entries := cache.Entries()
		const maxRestoreOutputs = 8
		if len(entries) > maxRestoreOutputs {
			entries = entries[len(entries)-maxRestoreOutputs:]
		}
		for index := len(entries) - 1; index >= 0; index-- {
			entry := entries[index]
			options.IndexedOutputs = append(options.IndexedOutputs, compaction.RestoreIndexedOutput{
				ID:       entry.ID,
				ToolName: entry.ToolName,
				Chars:    entry.Bytes,
			})
		}
	}
	return options
}

func measuredRequestForPrefix(prefixKey *string) *compaction.MeasuredRequest {
	if prefixKey == nil {
		return nil
	}
	return compaction.MeasuredRequestFor(*prefixKey)
}

// HandleAutoCompaction 是流式/TUI/headless 共用的自动压缩入口。
func HandleAutoCompaction(
	ctx context.Context,
	chatHistory []core.ChatHistoryItem,
	model schemas.ModelConfig,
	llmAPI apis.BaseLlmApi,
	options AutoCompactionOptions,
) AutoCompactionResult {
	if model.Model == "" && model.Name == "" {
		return AutoCompactionResult{ChatHistory: chatHistory, CompactionIndex: nil}
	}
	// 没有可用的 LLM API 就无法摘要：不启动后台准备，也不走同步摘要。
	if llmAPI == nil {
		coreutil.SessionLog.Warn("Auto-compaction skipped: no LLM API available")
		return AutoCompactionResult{ChatHistory: chatHistory, CompactionIndex: compaction.FindCompactionIndex(chatHistory)}
	}
	utilsModel := modelConfigToUtils(model)
	isHeadless := options.IsHeadless
	callbacks := options.Callbacks
	systemMessage := options.SystemMessage
	tools := options.Tools
	force := options.Force
	abortCtx := options.Abort
	if abortCtx == nil {
		abortCtx = ctx
	}

	// 到达本次调用前已有中断是决定而非错误：调用方停了轮次，历史必须原样保留。
	session := currentEngineSession(ctx)
	var sessionKey any
	if session != nil {
		sessionKey = session
	} else {
		sessionKey = "__default__"
	}
	if abortCtx.Err() != nil {
		asyncCompaction.Cancel(sessionKey)
		return AutoCompactionResult{
			ChatHistory:     chatHistory,
			CompactionIndex: compaction.FindCompactionIndex(chatHistory),
		}
	}

	initialGeneration := engineHistoryGeneration(ctx)
	compactionState := getCompactionState(sessionKey)
	if compactionState.InFlight {
		history := sessionHistory(ctx, session)
		return AutoCompactionResult{
			ChatHistory:     history,
			CompactionIndex: compaction.FindCompactionIndex(history),
		}
	}

	prefixKey := enginePromptCacheKey(ctx)
	breakerTripped := coreutil.IsCompactionBreakerTripped(compactionState)
	// force 来自估算之外（provider 因长度拒绝）， earns 恰好一次越过熔断的尝试；
	// 实际开始摘要时才花掉这个绕过名额，hook 拒绝或中断不消耗它。
	forceBypass := force && coreutil.CanForceCompactPastBreaker(compactionState)
	breakerOpen := breakerTripped && !forceBypass
	if forceBypass {
		coreutil.SessionLog.Warn("Forcing one compaction past the tripped breaker; further forces are refused until a compaction succeeds")
	}
	// 首次判断基于当下历史，且同时门控原地裁剪：每轮裁剪会重写已缓存的旧行，
	// 让前缀失效，代价远大于省下的 token。
	overThreshold := !breakerOpen && (force || compaction.ShouldAutoCompact(compaction.AutoCompactParams{
		ChatHistory:   chatHistory,
		Model:         utilsModel,
		SystemMessage: stringValue(systemMessage),
		Tools:         tools,
		Measured:      measuredRequestForPrefix(prefixKey),
		PrefixKey:     prefixKey,
	}))

	if !overThreshold && !breakerOpen {
		maybePrepareCompaction(ctx, prepareArgs{
			session:       sessionKey,
			chatHistory:   chatHistory,
			model:         model,
			llmAPI:        llmAPI,
			systemMessage: systemMessage,
			tools:         tools,
			prefixKey:     prefixKey,
			isHeadless:    isHeadless,
			callbacks:     callbacks,
		})
		return AutoCompactionResult{ChatHistory: chatHistory, CompactionIndex: nil}
	}

	// 到触发点时，准备好的摘要可直接换上，不再阻塞等模型；不可用就落到同步路径。
	if overThreshold && !force {
		if applied, ok := tryApplyPreparedCompaction(ctx, applyArgs{
			prepareArgs: prepareArgs{
				session:       sessionKey,
				chatHistory:   chatHistory,
				model:         model,
				llmAPI:        llmAPI,
				systemMessage: systemMessage,
				tools:         tools,
				prefixKey:     prefixKey,
				isHeadless:    isHeadless,
				callbacks:     callbacks,
			},
			expectedGeneration: initialGeneration,
			abortCtx:           abortCtx,
		}); ok {
			return applied
		}
	} else if force {
		// 强制压缩摘要的是当下的历史，不是旧快照的准备。
		asyncCompaction.Cancel(sessionKey)
	}

	contextLimit := utils.GetModelContextLimit(utilsModel, nil)
	contextWindow := float64(contextLimit)
	toolResultCompaction := coreutil.CompactToolCallOutputs(chatHistory, coreutil.DefaultToolResultKeepRecent, &coreutil.ToolHistoryCompactionOptions{
		MaxExcerptCharsForTool: func(toolName string) *int {
			return compaction.CompactedResultExcerptCharsForTool(toolName, &contextWindow)
		},
	})
	historyAfterToolResultCompaction := toolResultCompaction.History
	compactionIndex := compaction.FindCompactionIndex(historyAfterToolResultCompaction)
	expectedGeneration := initialGeneration

	if toolResultCompaction.TruncatedCount > 0 {
		persisted := replaceEngineHistoryIfGeneration(ctx, expectedGeneration, historyAfterToolResultCompaction)
		if !persisted {
			latestHistory := sessionHistory(ctx, session)
			return AutoCompactionResult{
				ChatHistory:     latestHistory,
				CompactionIndex: compaction.FindCompactionIndex(latestHistory),
			}
		}
		expectedGeneration = engineHistoryGeneration(ctx)
		if callbacks != nil {
			if callbacks.SetChatHistory != nil {
				callbacks.SetChatHistory(historyAfterToolResultCompaction)
			}
			if callbacks.SetCompactionIndex != nil {
				callbacks.SetCompactionIndex(compactionIndex)
			}
		}
	}

	// 裁剪可能已把历史压到阈值以下；provider 上次测量描述的是未裁剪请求，不再参考。
	shouldSummarize := !breakerOpen && (force || compaction.ShouldAutoCompact(compaction.AutoCompactParams{
		ChatHistory:   historyAfterToolResultCompaction,
		Model:         utilsModel,
		SystemMessage: stringValue(systemMessage),
		Tools:         tools,
		Measured:      nil,
		PrefixKey:     prefixKey,
	}))
	if !shouldSummarize {
		if toolResultCompaction.TruncatedCount == 0 {
			return AutoCompactionResult{ChatHistory: chatHistory, CompactionIndex: nil}
		}
		return AutoCompactionResult{
			ChatHistory:     historyAfterToolResultCompaction,
			CompactionIndex: compactionIndex,
			WasCompacted:    true,
			Summarized:      false,
		}
	}

	levelText := "Auto-compaction triggered"
	if isHeadless {
		levelText = "Auto-compaction triggered in headless mode"
	}
	coreutil.SessionLog.Info(levelText)

	// PreCompact 必须在摘要前跑，且每个会压缩的界面都要跑：操作者用它保留完整记录，也可以拒绝。
	preCompact := FirePreCompactHook(ctx, "auto", nil)
	if preCompact.Blocked {
		coreutil.SessionLog.Info("PreCompact hook refused the summarization; continuing as-is")
		return AutoCompactionResult{
			ChatHistory:     historyAfterToolResultCompaction,
			CompactionIndex: compactionIndex,
			WasCompacted:    toolResultCompaction.TruncatedCount > 0,
			Summarized:      false,
		}
	}

	asyncCompaction.Cancel(sessionKey)
	if forceBypass {
		compactionState = coreutil.RecordForceBypassUsed(compactionState)
	}
	compactionState.InFlight = true
	setCompactionState(sessionKey, compactionState)

	notifyCompactionStart(compaction.GetAutoCompactMessage(utilsModel), isHeadless, callbacks)

	systemMessageTokens := resolveSystemMessageTokens(ctx, systemMessage, model)
	compactResult, compactErr := compaction.CompactChatHistory(
		historyAfterToolResultCompaction,
		utilsModel,
		llmAPI,
		&compaction.CompactionOptions{
			Context:              abortCtx,
			SystemMessageTokens:  systemMessageTokens,
			Tools:                tools,
			ToolResultsCompacted: true,
			Summarize:            SummarizeWithEngine,
			Restore:              compactionRestoreOptions(ctx, session, preCompact.AdditionalContext),
		},
	)

	if compactErr == nil && abortCtx.Err() != nil {
		coreutil.SessionLog.Info("Compaction cancelled by interrupt; keeping the history")
		compactionState.InFlight = false
		compactionState.ConsecutiveFailures = 0
		compactionState.ConsecutiveNoProgress = 0
		compactionState.ForceBypassUsed = false
		setCompactionState(sessionKey, compactionState)
		return AutoCompactionResult{
			ChatHistory:     chatHistory,
			CompactionIndex: compaction.FindCompactionIndex(chatHistory),
		}
	}

	if compactErr == nil && compactResult != nil && compactResult.Abandoned {
		coreutil.SessionLog.Info("Compaction abandoned: the summary did not reduce the history; continuing with the original")
		compactionState = coreutil.RecordCompactionNoProgress(compactionState)
		setCompactionState(sessionKey, compactionState)
		if toolResultCompaction.TruncatedCount > 0 {
			return AutoCompactionResult{
				ChatHistory:     historyAfterToolResultCompaction,
				CompactionIndex: compactionIndex,
				WasCompacted:    true,
				Summarized:      false,
				Abandoned:       true,
			}
		}
		return AutoCompactionResult{
			ChatHistory:     chatHistory,
			CompactionIndex: nil,
			Abandoned:       true,
		}
	}

	if compactErr != nil {
		// 被取消的摘要以错误形式出现：不是失败，不报错也不动熔断。
		if abortCtx.Err() != nil {
			coreutil.SessionLog.Info("Compaction cancelled by interrupt; keeping the history")
			compactionState.InFlight = false
			compactionState.ConsecutiveFailures = 0
			compactionState.ConsecutiveNoProgress = 0
			compactionState.ForceBypassUsed = false
			setCompactionState(sessionKey, compactionState)
			return AutoCompactionResult{
				ChatHistory:     chatHistory,
				CompactionIndex: compaction.FindCompactionIndex(chatHistory),
			}
		}
		handleCompactionError(compactErr, isHeadless, callbacks)
		if toolResultCompaction.TruncatedCount > 0 {
			compactionState.InFlight = false
		} else {
			compactionState = coreutil.RecordCompactionFailure(compactionState)
		}
		setCompactionState(sessionKey, compactionState)
		if toolResultCompaction.TruncatedCount > 0 {
			return AutoCompactionResult{
				ChatHistory:     historyAfterToolResultCompaction,
				CompactionIndex: compactionIndex,
				WasCompacted:    true,
				Summarized:      false,
			}
		}
		return AutoCompactionResult{ChatHistory: chatHistory, CompactionIndex: nil}
	}

	persisted := replaceEngineHistoryIfGeneration(ctx, expectedGeneration, compactResult.CompactedHistory)
	if !persisted {
		compactionState.InFlight = false
		setCompactionState(sessionKey, compactionState)
		latestHistory := sessionHistory(ctx, session)
		return AutoCompactionResult{
			ChatHistory:     latestHistory,
			CompactionIndex: compaction.FindCompactionIndex(latestHistory),
		}
	}

	// 压缩后仍高于触发点等于没进展：固定前缀 + 摘要已经把预算占满，下一轮又要摘要。
	stillOverTrigger := compaction.ShouldAutoCompact(compaction.AutoCompactParams{
		ChatHistory:   compactResult.CompactedHistory,
		Model:         utilsModel,
		SystemMessage: stringValue(systemMessage),
		Tools:         tools,
		Measured:      nil,
		PrefixKey:     prefixKey,
	})
	if stillOverTrigger {
		compactionState = coreutil.RecordCompactionNoProgress(compactionState)
		coreutil.SessionLog.Warn("Compaction completed but the history is still at the trigger; counting as no progress")
	} else {
		compactionState = coreutil.RecordCompactionSuccess(compactionState)
	}
	setCompactionState(sessionKey, compactionState)

	index := compactResult.CompactionIndex
	handleCompactionSuccess(AutoCompactionResult{
		ChatHistory:     compactResult.CompactedHistory,
		CompactionIndex: &index,
	}, isHeadless, callbacks)

	return AutoCompactionResult{
		ChatHistory:     compactResult.CompactedHistory,
		CompactionIndex: &index,
		WasCompacted:    true,
		Summarized:      true,
	}
}

type prepareArgs struct {
	session       any
	chatHistory   []core.ChatHistoryItem
	model         schemas.ModelConfig
	llmAPI        apis.BaseLlmApi
	systemMessage *string
	tools         []utils.ChatCompletionTool
	prefixKey     *string
	isHeadless    bool
	callbacks     *AutoCompactionCallbacks
}

// maybePrepareCompaction 在用量超过触发点的 prepare 比例后启动后台摘要；前台轮次不受影响。
func maybePrepareCompaction(ctx context.Context, args prepareArgs) {
	ratio := prepareRatio()
	if ratio <= 0 {
		return
	}
	utilsModel := modelConfigToUtils(args.model)
	usage := compaction.CompactionUsageFor(compaction.AutoCompactParams{
		ChatHistory:   args.chatHistory,
		Model:         utilsModel,
		SystemMessage: stringValue(args.systemMessage),
		Tools:         args.tools,
		Measured:      measuredRequestForPrefix(args.prefixKey),
		PrefixKey:     args.prefixKey,
	})
	if float64(usage.InputTokens) < float64(usage.CompactAtTokens)*ratio {
		return
	}

	before := asyncCompaction.Status(args.session)
	timeout := prepareTimeoutMs()
	prepared := asyncCompaction.MaybePrepare(
		args.session,
		args.chatHistory,
		func(runCtx context.Context) (*compaction.CompactionResult, error) {
			preCompact := FirePreCompactHook(runCtx, "auto", nil)
			if preCompact.Blocked {
				coreutil.SessionLog.Info("PreCompact hook refused the background summary; not preparing")
				return nil, nil
			}
			systemMessageTokens := resolveSystemMessageTokens(ctx, args.systemMessage, args.model)
			return compaction.CompactChatHistory(
				args.chatHistory,
				utilsModel,
				args.llmAPI,
				&compaction.CompactionOptions{
					Context:             runCtx,
					SystemMessageTokens: systemMessageTokens,
					Tools:               args.tools,
					Summarize:           SummarizeWithEngine,
					Restore:             compactionRestoreOptions(ctx, currentEngineSession(ctx), preCompact.AdditionalContext),
				},
			)
		},
		&compaction.AsyncCompactionPrepareOptions{TimeoutMs: &timeout},
	)
	if prepared != nil && before.Status == compaction.AsyncCompactionIdle {
		coreutil.SessionLog.Info("Preparing context summary in the background", map[string]any{
			"inputTokens":     usage.InputTokens,
			"compactAtTokens": usage.CompactAtTokens,
		})
		if !args.isHeadless && args.callbacks != nil && args.callbacks.OnSystemMessage != nil {
			args.callbacks.OnSystemMessage("Preparing context summary in the background...")
		}
	}
}

type applyArgs struct {
	prepareArgs
	expectedGeneration int
	abortCtx           context.Context
}

// tryApplyPreparedCompaction 在触发点换上准备好的摘要；不可用时返回 false 走同步压缩。
func tryApplyPreparedCompaction(ctx context.Context, args applyArgs) (AutoCompactionResult, bool) {
	prepared := asyncCompaction.Get(args.session)
	if prepared == nil {
		return AutoCompactionResult{}, false
	}
	preparedStatus := prepared.Status
	if preparedStatus == compaction.AsyncCompactionFailed || preparedStatus == compaction.AsyncCompactionBlocked {
		asyncCompaction.Take(args.session)
		return AutoCompactionResult{}, false
	}

	if preparedStatus == compaction.AsyncCompactionPreparing {
		// 已在途中：等剩余时间也比从零跑同步摘要短；用户停止则立刻取消而不是等它跑完。
		aborted := false
		if args.abortCtx != nil {
			select {
			case <-prepared.Done:
			case <-args.abortCtx.Done():
				aborted = true
			}
		} else {
			<-prepared.Done
		}
		if aborted || (args.abortCtx != nil && args.abortCtx.Err() != nil) {
			asyncCompaction.Cancel(args.session)
			return AutoCompactionResult{
				ChatHistory:     args.chatHistory,
				CompactionIndex: compaction.FindCompactionIndex(args.chatHistory),
			}, true
		}
	}

	asyncCompaction.Take(args.session)
	if prepared.Status != compaction.AsyncCompactionReady || prepared.Result == nil {
		if prepared.Error != nil {
			coreutil.SessionLog.Warn("Background summary failed; falling back to synchronous compaction", map[string]any{
				"error": utils.FormatError(prepared.Error),
			})
		}
		return AutoCompactionResult{}, false
	}

	merged := compaction.MergePreparedCompaction(prepared, args.chatHistory)
	if merged == nil {
		coreutil.SessionLog.Info("Prepared summary no longer matches the history; discarding it")
		return AutoCompactionResult{}, false
	}
	utilsModel := modelConfigToUtils(args.model)
	// 准备期间来了大尾巴：合并后的历史仍超触发点，诚实的做法是对当前历史做同步压缩。
	if compaction.ShouldAutoCompact(compaction.AutoCompactParams{
		ChatHistory:   merged,
		Model:         utilsModel,
		SystemMessage: stringValue(args.systemMessage),
		Tools:         args.tools,
		Measured:      nil,
		PrefixKey:     args.prefixKey,
	}) {
		coreutil.SessionLog.Info("Prepared summary leaves the history over the trigger; discarding it")
		return AutoCompactionResult{}, false
	}

	persisted := replaceEngineHistoryIfGeneration(ctx, args.expectedGeneration, merged)
	if !persisted {
		latestHistory := sessionHistory(ctx, currentEngineSession(ctx))
		return AutoCompactionResult{
			ChatHistory:     latestHistory,
			CompactionIndex: compaction.FindCompactionIndex(latestHistory),
		}, true
	}

	state := getCompactionState(args.session)
	setCompactionState(args.session, coreutil.RecordCompactionSuccess(state))
	index := compaction.FindCompactionIndex(merged)
	handleCompactionSuccess(AutoCompactionResult{
		ChatHistory:     merged,
		CompactionIndex: index,
	}, args.isHeadless, args.callbacks)
	coreutil.SessionLog.Info("Applied background-prepared context summary", map[string]any{
		"snapshotLength": len(prepared.Snapshot),
		"tailLength":     len(args.chatHistory) - len(prepared.Snapshot),
		"waitedMs":       nowMs() - prepared.StartedAt,
	})
	return AutoCompactionResult{
		ChatHistory:     merged,
		CompactionIndex: index,
		WasCompacted:    true,
		Summarized:      true,
	}, true
}
