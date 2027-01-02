// 主对话循环：每轮取系统提示词与工具、请求前准备（压缩 + 缓存判定）、
// 处理流式响应、长度/空回复恢复、提交工具调用、压缩检查点与验证阶段，直到轮次结束。
//
// 来源：core/stream/streamChatResponse.ts
package stream

import (
	"context"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/cache"
	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/plans"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/tools/selection"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// TrackCompactionReductionHook 记录一次压缩的缩减比例（core/session/index.ts，batch 14）。
// shortcut: core/session（batch 14）未落盘，默认空实现。
var TrackCompactionReductionHook = func(reductionRatio float64) {}

// resetSectionBaselinesAfterCompaction 在压缩后清掉 section 基线并把已有更新重新指向新尾部：
// 压缩已是一次被接受的缓存未命中，下一轮可自由地重建前缀。
func resetSectionBaselinesAfterCompaction(state *TurnState, historyLength int) {
	if state.SystemPrompt.Sections != nil {
		ClearSectionBaselines(state.SystemPrompt.Sections)
	}
	ReanchorSystemPromptUpdates(state.SystemPrompt, historyLength)
}

// persistUserBriefToSession 让 brief 在会话记录里也可见（不只出现在请求里）。
func persistUserBriefToSession(ctx context.Context) {
	services, ok := engine.TryEngineServices(ctx)
	if !ok || services.ChatHistory == nil || !services.ChatHistory.IsReady() {
		return
	}
	current := services.ChatHistory.GetHistory()
	enabled := true
	briefed, brief, item := agent.WithUserBrief(current, agent.UserBriefContext{Enabled: &enabled})
	if brief != nil && item != nil {
		services.ChatHistory.SetHistory(briefed)
	}
}

// appendHiddenHistoryItem 通过会话服务追加仅模型可见的历史项；服务不可用时保留在本地。
func appendHiddenHistoryItem(ctx context.Context, chatHistory []core.ChatHistoryItem, item core.ChatHistoryItem) []core.ChatHistoryItem {
	if services, ok := engine.TryEngineServices(ctx); ok && services.ChatHistory != nil && services.ChatHistory.IsReady() {
		services.ChatHistory.AddHistoryItem(item)
		return services.ChatHistory.GetHistory()
	}
	return append(append([]core.ChatHistoryItem{}, chatHistory...), item)
}

// StreamChatResponse 运行一整轮对话循环。
func StreamChatResponse(
	ctx context.Context,
	chatHistory []core.ChatHistoryItem,
	model schemas.ModelConfig,
	llmAPI apis.BaseLlmApi,
	abortCtx context.Context,
	callbacks *StreamCallbacks,
	isCompacting bool,
	turnBudgetLimits *loop.TurnBudgetLimits,
	runOverrides *StreamRunOverrides,
) (string, error) {
	// 压缩请求自带前缀，不是时间提醒描述的 agent 轮次，必须永不携带提醒。
	var turnTimeInjector *coreutil.TurnTimeInjector
	if !isCompacting {
		if runOverrides != nil && runOverrides.TurnTimeInjector != nil {
			turnTimeInjector = runOverrides.TurnTimeInjector
		} else {
			turnTimeInjector = coreutil.NewTurnTimeInjector(nil)
		}
		turnTimeInjector.StartTurn()
		defer turnTimeInjector.EndTurn()
	}
	return runStreamChatResponse(ctx, chatHistory, model, llmAPI, abortCtx, callbacks, isCompacting, turnBudgetLimits, runOverrides, turnTimeInjector)
}

func runStreamChatResponse(
	ctx context.Context,
	chatHistory []core.ChatHistoryItem,
	model schemas.ModelConfig,
	llmAPI apis.BaseLlmApi,
	abortCtx context.Context,
	callbacks *StreamCallbacks,
	isCompacting bool,
	turnBudgetLimits *loop.TurnBudgetLimits,
	runOverrides *StreamRunOverrides,
	turnTimeInjector *coreutil.TurnTimeInjector,
) (string, error) {
	if abortCtx == nil {
		abortCtx = ctx
	}
	coreutil.SessionLog.Debug("streamChatResponse called", map[string]any{
		"model":         model.Model,
		"historyLength": len(chatHistory),
		"hasCallbacks":  callbacks != nil,
	})

	var services *engine.EngineServices
	if scoped, ok := engine.TryEngineServices(ctx); ok {
		services = scoped
	}

	isHeadless := false
	if runOverrides != nil && runOverrides.IsHeadless != nil {
		isHeadless = *runOverrides.IsHeadless
	} else if services != nil && services.ToolPermissions != nil {
		isHeadless = services.ToolPermissions.IsHeadless()
	}
	// 整个轮次冻结：轮次之间切模式不能让提示词或请求头在缓存前缀下改变。
	mode := ""
	if runOverrides != nil && runOverrides.Mode != nil {
		mode = *runOverrides.Mode
	} else if services != nil && services.ToolPermissions != nil {
		mode = string(services.ToolPermissions.GetState().CurrentMode)
	}

	fullResponse := ""
	finalResponse := ""
	continuedLengthText := false
	promptCacheKey := ""
	if key := engine.SessionPromptCacheKey(ctx); key != nil {
		promptCacheKey = *key
	} else if key := cache.CurrentPromptCacheKey(); key != nil {
		promptCacheKey = *key
	}
	overrideSystemMessage := ""
	if runOverrides != nil && runOverrides.SystemMessage != nil {
		overrideSystemMessage = *runOverrides.SystemMessage
	}
	state := CreateTurnState(turnBudgetLimits, promptCacheKey, overrideSystemMessage)
	var verification *VerificationPhase
	if !isCompacting {
		verification = NewVerificationPhase(ctx)
	}
	toolBatch := 0
	// 工具可并行执行：尾部提醒与结果回调会同时改这些共享状态，必须串行化。
	var toolStateMu sync.Mutex

	// 工具数组属于缓存前缀，整轮固定，只在轮次重新开始时重建。
	var permissionTable *ToolPermissions
	var canDelegate bool
	var advertise *permissions.AdvertiseBasis
	if runOverrides != nil {
		permissionTable = runOverrides.Permissions
		if runOverrides.CanDelegate != nil {
			canDelegate = *runOverrides.CanDelegate
		}
		advertise = runOverrides.Advertise
	}
	fullMode := selection.SessionFullModeEnabled()
	largeTask := !fullMode && selection.IsLargeTaskHistory(chatHistory)
	rawTools := selection.GetRequestToolsForMode(isHeadless, permissionTable, canDelegate, advertise, largeTask, fullMode)
	var toolOverrides map[string]schemas.ToolOverrideConfig
	if model.ChatOptions != nil {
		toolOverrides = model.ChatOptions.ToolOverrides
	}
	rawTools = tools.ApplyChatCompletionToolOverrides(rawTools, toolOverrides)
	codeMode := tools.IsCodeModeEnabled()
	rawTools = tools.ApplyModelToolPolicy(rawTools, tools.ResolveModelToolPolicy(model.Provider, model.Model, codeMode))
	rawTools = tools.ApplyToolTransforms(rawTools, tools.ToolTransformContext{
		Provider: model.Provider,
		Model:    model.Model,
		CodeMode: codeMode,
	})
	toolDefs := coreToolsToChatTools(rawTools)

	// finish 结束回合、告诉调用方原因并返回已产出的文本；每个出口都经过这里，不会静默结束。
	finish := func(reason loop.TerminationReason) (string, error) {
		if callbacks != nil && callbacks.OnTurnTerminated != nil {
			detail := &TurnTerminatedDetail{
				MaxSteps: state.Budget.Limits.MaxSteps,
				Notice:   loop.DescribeTermination(reason, &loop.TerminationDetail{MaxSteps: state.Budget.Limits.MaxSteps}),
			}
			if reason == loop.TerminationVerificationFailed && verification != nil {
				detail.Readiness = verification.Readiness()
			}
			callbacks.OnTurnTerminated(reason, detail)
		}
		coreutil.SessionLog.Debug("streamChatResponse terminated", map[string]any{
			"reason":              reason,
			"steps":               state.Budget.StepsDone,
			"totalResponseLength": len([]rune(fullResponse)),
			"totalMessages":       len(chatHistory),
		})
		if isHeadless {
			return finalResponse, nil
		}
		return fullResponse, nil
	}

	// 对已写下的计划执行：当前步骤的小提醒随本轮首个请求发送，进缓存前缀之外的尾部。
	var planStepReminder string
	if !isCompacting && mode != "plan" {
		if reminder, ok := plans.CurrentPlanStepReminder(plans.PlanFileOptions{}); ok {
			planStepReminder = reminder
		}
	}

	// brief 属于用户轮次：委派运行与压缩调用不带。
	if runOverrides == nil && !isCompacting && agent.GetUserBriefEnabled() {
		enabled := true
		briefed, _, item := agent.WithUserBrief(chatHistory, agent.UserBriefContext{Enabled: &enabled})
		if item != nil {
			chatHistory = briefed
			persistUserBriefToSession(ctx)
		}
	}

	for {
		// 取消信号曾在此被忽略，导致取消后的轮次继续请求模型直到恰好没有工具调用。
		if abortCtx.Err() != nil {
			reason := loop.TerminationUserAbort
			if context.Cause(abortCtx) == loop.RequestTimeoutAbort {
				reason = loop.TerminationRequestTimeout
			}
			return finish(reason)
		}

		// 在轮前检查而不是轮后：已超预算的轮次直接结束，不再多花一轮去发现。
		if state.Budget.StepsExhausted() {
			return finish(loop.TerminationMaxSteps)
		}

		// 一轮即一次缓存迭代：几轮没被引用的溢出工具结果在此淘汰，被再读过的空闲计时会重置。
		if !isCompacting {
			tools.AdvanceCurrentSessionToolResultCache()
		}

		chatHistory = RefreshChatHistoryFromService(ctx, chatHistory, isCompacting)
		coreutil.SessionLog.Debug("Starting conversation iteration")

		// 每轮取一次系统提示词（权限模式可改变它）。
		nextSystemMessage := overrideSystemMessage
		if runOverrides == nil || runOverrides.SystemMessage == nil {
			if services != nil && services.SystemMessage != nil {
				if text, err := services.SystemMessage.GetSystemMessage(mode); err == nil {
					nextSystemMessage = text
				}
			}
		} else {
			nextSystemMessage = *runOverrides.SystemMessage
		}
		prefixNext := nextSystemMessage
		var sectionAppends []string
		var environmentContext *string
		type plannedSection struct{ ID, Text string }
		var plannedSections []plannedSection

		// section 级重新注入：模型已知的 section 保留前缀字节，变更以历史内追加重述。
		if (runOverrides == nil || runOverrides.SystemMessage == nil) && services != nil && services.SystemMessage != nil {
			if sections, err := services.SystemMessage.GetSystemMessageSections(mode); err == nil && len(sections) > 0 {
				for _, section := range sections {
					if section.Name == ENVIRONMENT_SECTION_ID {
						text := section.Text
						environmentContext = &text
						continue
					}
					plannedSections = append(plannedSections, plannedSection{ID: section.Name, Text: section.Text})
				}
				if state.SystemPrompt.Sections == nil {
					state.SystemPrompt.Sections = CreateSectionBaselines()
				}
				// 历史首条被 seed 的 system 项不在线上（请求头携带提示词），不能让追加更新被它保留。
				sliced := chatHistory
				if len(chatHistory) > 0 && chatHistory[0].Message.Role == "system" {
					sliced = chatHistory[1:]
				}
				retainedParts := make([]string, 0, len(sliced))
				for _, item := range sliced {
					retainedParts = append(retainedParts, messageText(item))
				}
				retainedHistory := joinLines(retainedParts)
				sectionInputs := make([]SectionInput, 0, len(plannedSections))
				for _, section := range plannedSections {
					sectionInputs = append(sectionInputs, SectionInput{ID: section.ID, Text: section.Text})
				}
				plan := PlanSectionReinjection(PlanSectionReinjectionInput{
					Sections:         sectionInputs,
					Baselines:        state.SystemPrompt.Sections,
					RetainedHistory:  retainedHistory,
					ExistingUpdates:  state.SystemPrompt.Updates,
					CarriesInHistory: carriesInHistorySystemMessages(llmAPI, model.Model),
				})
				prefixNext = plan.PrefixText
				sectionAppends = plan.Appends
				if plan.PrefixRewritten {
					state.SystemPrompt.Previous = nil
					state.SystemPrompt.Request = nil
					state.SystemPrompt.Updates = nil
					state.SystemPrompt.UpdateAnchors = nil
				}
				for _, verdict := range plan.PerSection {
					coreutil.SessionLog.Debug("System section " + verdict.ID + ": " + verdict.Action)
				}
			}
		}

		historyLength := len(chatHistory)
		supportsInHistory := (*bool)(nil)
		if model.ChatOptions != nil {
			supportsInHistory = model.ChatOptions.SupportsInHistorySystemUpdates
		}
		advancedPrompt := AdvanceSystemPrompt(AdvanceSystemPromptInput{
			State:                   state.SystemPrompt,
			Next:                    prefixNext,
			ModelName:               model.Model,
			HistoryLength:           &historyLength,
			SupportsInHistoryUpdate: supportsInHistory,
			CarriesInHistory:        carriesInHistorySystemMessages(llmAPI, model.Model),
		})
		if advancedPrompt.Action == SystemPromptActionRewrite {
			// 重写后的前缀携带每个 section 的当前字节，按 section 的事实从这次构建重新开始。
			if state.SystemPrompt.Sections != nil {
				ClearSectionBaselines(state.SystemPrompt.Sections)
				for _, section := range plannedSections {
					snapshot := SectionSnapshot{ID: section.ID, Hash: HashSectionText(section.Text), Text: section.Text}
					state.SystemPrompt.Sections.ByID[section.ID] = SectionBaseline{
						Prefix: SectionPrefixBaseline{Snapshot: snapshot},
						Told:   SectionToldBaseline{Snapshot: snapshot, Via: "prefix"},
					}
				}
			}
		} else if len(sectionAppends) > 0 {
			AppendSystemPromptUpdates(state.SystemPrompt, sectionAppends, len(chatHistory))
		}
		for _, warning := range advancedPrompt.Warnings {
			coreutil.SessionLog.Warn(warning)
		}
		systemMessage := advancedPrompt.SystemMessage

		requestHeader := cache.RequestHeader{
			Model:                model.Model,
			SystemMessage:        &systemMessage,
			SystemMessageUpdates: state.SystemPrompt.Updates,
			Tools:                toolsAsAny(toolDefs),
			Mode:                 &mode,
		}
		if model.DefaultCompletionOptions != nil {
			requestHeader.Temperature = model.DefaultCompletionOptions.Temperature
			if model.DefaultCompletionOptions.MaxTokens != nil {
				maxTokens := int(*model.DefaultCompletionOptions.MaxTokens)
				requestHeader.MaxTokens = &maxTokens
			}
		}

		// 请求前自动压缩检查点（现已计入工具）。
		forcingCompaction := TakeForcedCompaction(state)
		prepared, prepErr := PrepareRoundRequest(ctx, PrepareRoundOptions{
			ChatHistory:      chatHistory,
			RequestHeader:    requestHeader,
			PromptCacheKey:   stringPtr(promptCacheKey),
			PrefixScope:      overrideString(runOverrides, func(r *StreamRunOverrides) string { return r.PrefixScope }),
			IsCompacting:     isCompacting,
			ColdTurn:         state.ColdTurn,
			HistoryRewritten: state.HistoryRewritten,
			ForceCompaction:  forcingCompaction,
			Compaction: CompactionRoundConfig{
				Model:         model,
				LlmAPI:        llmAPI,
				IsHeadless:    isHeadless,
				Callbacks:     callbacks,
				SystemMessage: systemMessage,
				Tools:         toolDefs,
				Abort:         abortCtx,
			},
		})
		if prepErr != nil {
			return "", prepErr
		}
		chatHistory = prepared.ChatHistory
		if prepared.Compacted {
			NoteCompaction(state)
			resetSectionBaselinesAfterCompaction(state, len(chatHistory))
		}
		preAPIReductionRatio := prepared.ReductionRatio
		preAPISummarized := prepared.Summarized
		previousRequestHeader := prepared.PreviousHeader
		cachePrefixVerdict := prepared.Verdict

		toolNames := make([]string, 0, len(rawTools))
		for _, tool := range rawTools {
			toolNames = append(toolNames, tool.Function.Name)
		}
		coreutil.SessionLog.Debug("Tools prepared", map[string]any{
			"toolCount": len(rawTools),
			"toolNames": toolNames,
		})

		if state.ColdTurn && planStepReminder != "" {
			if content := FormatTailReminder(planStepReminder); content != "" {
				chatHistory = appendHiddenHistoryItem(ctx, chatHistory, core.ChatHistoryItem{
					Message: core.ChatMessage{Role: "user", Content: content},
					Hidden:  true,
				})
			}
		}

		// 时间/运行时提醒只从尾部加入历史，绝不重写旧行，保证后续请求以相同字节开头。
		if turnTimeInjector != nil {
			if reminder := turnTimeInjector.Due(); reminder != nil {
				if content := FormatTailReminder(reminder.Text); content != "" {
					chatHistory = appendHiddenHistoryItem(ctx, chatHistory, core.ChatHistoryItem{
						Message: core.ChatMessage{Role: "user", Content: content},
						Hidden:  true,
					})
				}
			}
		}

		// 每轮附件同样只从尾部加入，避免动态列表改动系统提示词让缓存前缀失效。
		if text := collectAttachments(state, mode, isCompacting); text != "" {
			if content := FormatTailReminder(text); content != "" {
				chatHistory = appendHiddenHistoryItem(ctx, chatHistory, core.ChatHistoryItem{
					Message: core.ChatMessage{Role: "user", Content: content},
					Hidden:  true,
				})
			}
		}

		// 请求即将发出，下一轮缓存间隔从这里量起。
		compaction.NoteRequestSent(nowMs())

		result, streamErr := ProcessStreamingResponse(ctx, ProcessStreamingResponseOptions{
			ChatHistory:                chatHistory,
			Model:                      model,
			LlmAPI:                     llmAPI,
			Abort:                      abortCtx,
			Callbacks:                  callbacks,
			IsHeadless:                 isHeadless,
			Tools:                      toolDefs,
			SystemMessage:              systemMessage,
			SystemMessageUpdates:       state.SystemPrompt.Updates,
			SystemMessageUpdateAnchors: state.SystemPrompt.UpdateAnchors,
			EnvironmentContext:         environmentContext,
			IsCompacting:               isCompacting,
			CachePrefixVerdict:         cachePrefixVerdict,
			CachePrefixComparison:      &CachePrefixComparison{Previous: previousRequestHeader, Current: requestHeader},
			AgentType:                  nonEmptyOverride(runOverrides, func(r *StreamRunOverrides) string { return r.AgentType }),
			SessionID:                  nonEmptyOverride(runOverrides, func(r *StreamRunOverrides) string { return r.SessionID }),
			SystemPromptRewritten:      advancedPrompt.Action == SystemPromptActionRewrite,
		})
		if streamErr != nil {
			return "", streamErr
		}
		content := result.Content
		toolCalls := result.ToolCalls
		shouldContinue := result.ShouldContinue
		usage := result.Usage
		loopDetection := result.LoopDetection
		terminalStop := result.TerminalStop
		terminalStopMessage := result.TerminalStopMessage
		reasoning := result.Reasoning
		sentHistoryLength := result.SentHistoryLength
		finishReason := result.FinishReason

		NoteRequestCompleted(state)
		state.ContextBudget.RecordRequest(usagePromptTokens(usage))
		measuredHistoryLength := len(chatHistory)
		if sentHistoryLength != nil {
			measuredHistoryLength = *sentHistoryLength
		}
		if promptTokens := usagePromptTokens(usage); promptTokens != nil {
			compaction.NoteMeasuredRequest(promptCacheKey, *promptTokens, measuredHistoryLength)
		} else {
			compaction.NoteMeasuredRequest(promptCacheKey, nil, measuredHistoryLength)
		}

		outcome := ClassifyRoundOutcome(RoundOutcomeInput{
			Aborted:               abortCtx.Err() != nil,
			AbortReason:           context.Cause(abortCtx),
			TerminalStop:          terminalStop,
			LoopDetection:         loopDetection,
			OverflowRecoveries:    state.OverflowRecoveries,
			MaxOverflowRecoveries: loop.OverflowRecoveries,
		})

		if outcome.Kind == RoundOutcomeAbort {
			// 用户停了轮次；仍在准备的后台摘要不能再继续花 token。
			CancelAsyncCompaction(ctx)
			fullResponse += content
			finalResponse = UpdateFinalResponse(content, false, isHeadless, finalResponse)
			HandleContentDisplay(content, callbacks, isHeadless)
			HandleToolCalls(ctx, HandleToolCallsOptions{
				ToolCalls:    nil,
				ChatHistory:  chatHistory,
				Content:      content,
				Callbacks:    callbacks,
				IsHeadless:   isHeadless,
				IsCompacting: isCompacting,
				Usage:        usage,
				Reasoning:    &reasoning,
			})
			return finish(outcome.Reason)
		}

		// 长度拒绝是 agent 唯一能靠改历史修复的故障：先压缩，再用同一轮重发。
		if outcome.Kind == RoundOutcomeOverflow {
			if outcome.Exhausted {
				reasonText := ""
				if terminalStopMessage != nil {
					reasonText = *terminalStopMessage
				} else {
					reasonText = i18n.T("stream.providerRefusedRequest", nil)
				}
				return "", &streamError{i18n.T("stream.contextLengthExceededAfterCompactions", map[string]any{
					"count":  state.OverflowRecoveries,
					"reason": reasonText,
				})}
			}
			NoteOverflowRecovery(state, loop.OverflowRecoveries)
			coreutil.SessionLog.Warn("Context window overflow: compacting and retrying", map[string]any{
				"attempt":     state.OverflowRecoveries,
				"maxAttempts": loop.OverflowRecoveries,
				"error":       stringValue(terminalStopMessage),
			})
			if callbacks != nil && callbacks.OnSystemMessage != nil {
				callbacks.OnSystemMessage("Context window overflow: compacting the conversation and retrying (" + itoa(state.OverflowRecoveries) + "/" + itoa(loop.OverflowRecoveries) + ").")
			}
			continue
		}

		// 只在同类故障仍有预算时重试；预算耗尽就结束，因为重试不变的故障只是烧 token。
		if outcome.Kind == RoundOutcomeTerminal {
			if state.TerminalStops.ShouldRetry(outcome.Stop) {
				coreutil.SessionLog.Debug("Retrying round after early stream end", map[string]any{
					"kind":    outcome.Stop,
					"attempt": state.TerminalStops.RetriesUsed(outcome.Stop),
				})
				continue
			}
			return finish(loop.TerminationStreamStall)
		}

		if outcome.Kind == RoundOutcomeLoop {
			coreutil.SessionLog.Warn("Repetitive output detected", map[string]any{
				"kind":        outcome.Detection.Kind,
				"repetitions": outcome.Detection.Repetitions,
				"fingerprint": outcome.Detection.Fingerprint,
			})
			return finish(loop.TerminationLoopDetected)
		}

		// 长度结束是截断回复而非完成：纯文本续写，截断的工具调用作废并让模型重发，预算耗尽则截断结束。
		lengthRecovery := ClassifyLengthFinish(finishReason, len(toolCalls), &state.LengthRecovery)
		if lengthRecovery.Kind != LengthRecoveryNone {
			if promptTokens := usagePromptTokens(usage); promptTokens != nil {
				utilsModel := modelConfigToUtils(model)
				contextWindow := float64(utils.GetModelContextLimit(utilsModel, nil))
				maxOutput := float64(utils.GetModelMaxTokens(utilsModel, nil))
				budget, _ := coreutil.ResolveDynamicCompactionBudget(contextWindow, coreutil.DynamicCompactionOverrides{MaxOutputTokens: &maxOutput})
				if *promptTokens > budget.CompactAtTokens {
					state.ForceNextCompaction = true
				}
			}
			fullResponse += content
			HandleContentDisplay(content, callbacks, isHeadless)

			if lengthRecovery.Kind == LengthRecoveryExhausted {
				attempts := state.LengthRecovery.TextContinuations + state.LengthRecovery.ToolRetries
				notice := LengthTruncationNotice(attempts)
				coreutil.SessionLog.Warn("Length recovery budget spent; turn ends truncated", map[string]any{
					"attempts":      attempts,
					"withToolCalls": lengthRecovery.WithToolCalls,
				})
				if callbacks != nil && callbacks.OnSystemMessage != nil {
					callbacks.OnSystemMessage(notice)
				}
				if lengthRecovery.WithToolCalls {
					chatHistory = VoidTruncatedToolCalls(ctx, VoidTruncatedToolCallsOptions{
						ToolCalls:   toolCalls,
						ChatHistory: chatHistory,
						Content:     content,
						Usage:       usage,
						Reasoning:   &reasoning,
					})
				} else {
					noticeContent := "[" + notice + "]"
					if content != "" {
						noticeContent = content + "\n\n[" + notice + "]"
					}
					HandleToolCalls(ctx, HandleToolCallsOptions{
						ToolCalls:    nil,
						ChatHistory:  chatHistory,
						Content:      noticeContent,
						Callbacks:    callbacks,
						IsHeadless:   isHeadless,
						IsCompacting: isCompacting,
						Usage:        usage,
						Reasoning:    &reasoning,
					})
					fullResponse += "\n\n[" + notice + "]"
				}
				finalResponse = UpdateFinalResponse(fullResponse, false, isHeadless, finalResponse)
				return finish(loop.TerminationStreamStall)
			}

			if lengthRecovery.Kind == LengthRecoveryContinueText {
				state.LengthRecovery.TextContinuations++
				continuedLengthText = true
				coreutil.SessionLog.Info("Continuing length-truncated reply", map[string]any{
					"attempt":      lengthRecovery.Attempt,
					"finishReason": stringValue(finishReason),
				})
				if callbacks != nil && callbacks.OnSystemMessage != nil {
					callbacks.OnSystemMessage(LengthContinuationNotice(lengthRecovery.Attempt))
				}
				HandleToolCalls(ctx, HandleToolCallsOptions{
					ToolCalls:   nil,
					ChatHistory: chatHistory,
					Content:     content,
					Callbacks:   callbacks,
					IsHeadless:  isHeadless,
					Usage:       usage,
					Reasoning:   &reasoning,
				})
				chatHistory = AppendLengthContinuation(ctx, chatHistory)
			} else {
				state.LengthRecovery.ToolRetries++
				if callbacks != nil && callbacks.OnSystemMessage != nil {
					callbacks.OnSystemMessage(LengthToolRetryNotice(lengthRecovery.Attempt))
				}
				chatHistory = VoidTruncatedToolCalls(ctx, VoidTruncatedToolCallsOptions{
					ToolCalls:   toolCalls,
					ChatHistory: chatHistory,
					Content:     content,
					Usage:       usage,
					Reasoning:   &reasoning,
				})
			}
			if state.Budget.RecordStep() == loop.TurnBudgetStepsExhausted {
				return finish(loop.TerminationMaxSteps)
			}
			if callbacks != nil && callbacks.OnRoundBoundary != nil {
				if _, err := callbacks.OnRoundBoundary(ctx); err != nil {
					return "", err
				}
			}
			continue
		}
		// 在输出预算内完成的轮次清空恢复计数：下次截断是新的意外，不是这次续写。
		state.LengthRecovery.TextContinuations = 0
		state.LengthRecovery.ToolRetries = 0

		// 没有可见输出：分类"哪种空"区分内容过滤（不重试）与只有推理/上游抖动（按提示重试）。
		emptyClassification := ClassifyEmptyResponse(content, reasoning, len(toolCalls), finishReason)
		if emptyClassification.Kind != "not_empty" {
			HandleContentDisplay(content, callbacks, isHeadless)
			kind := EmptyResponseKind(emptyClassification.Kind)

			if !emptyClassification.Retryable {
				notice := EmptyResponseTerminalNotice(kind)
				coreutil.SessionLog.Warn("Model returned an empty reply; not retrying", map[string]any{
					"kind":         kind,
					"finishReason": stringValue(finishReason),
				})
				if callbacks != nil && callbacks.OnSystemMessage != nil {
					callbacks.OnSystemMessage(notice)
				}
				if kind == EmptyResponseContentFilter {
					return finish(loop.TerminationContentFiltered)
				}
				return finish(loop.TerminationEmptyResponse)
			}

			if state.EmptyResponse.Retries >= MaxEmptyResponseRetries {
				notice := EmptyResponseTerminalNotice(kind)
				coreutil.SessionLog.Warn("Empty-response recovery budget spent", map[string]any{
					"kind":         kind,
					"attempts":     state.EmptyResponse.Retries,
					"finishReason": stringValue(finishReason),
				})
				if callbacks != nil && callbacks.OnSystemMessage != nil {
					callbacks.OnSystemMessage(notice)
				}
				// 干净的 stop 且什么都没有，对调用方仍算完成轮次；其它可重试类型以失败结束。
				if kind == EmptyResponseTransientEmpty {
					return finish(loop.TerminationNoToolCalls)
				}
				return finish(loop.TerminationEmptyResponse)
			}

			state.EmptyResponse.Retries++
			attempt := state.EmptyResponse.Retries
			coreutil.SessionLog.Info("Recovering from an empty model reply", map[string]any{
				"kind":         kind,
				"attempt":      attempt,
				"finishReason": stringValue(finishReason),
				"hadReasoning": trimText(reasoning) != "",
			})
			if callbacks != nil && callbacks.OnSystemMessage != nil {
				callbacks.OnSystemMessage(EmptyResponseRetryNotice(kind, attempt, MaxEmptyResponseRetries))
			}
			if nudge := EmptyResponseNudge(kind); nudge != nil {
				chatHistory = appendHiddenHistoryItem(ctx, chatHistory, core.ChatHistoryItem{
					Message: core.ChatMessage{Role: "user", Content: *nudge},
					Hidden:  true,
				})
			}
			if state.Budget.RecordStep() == loop.TurnBudgetStepsExhausted {
				return finish(loop.TerminationMaxSteps)
			}
			if callbacks != nil && callbacks.OnRoundBoundary != nil {
				if _, err := callbacks.OnRoundBoundary(ctx); err != nil {
					return "", err
				}
			}
			continue
		}
		state.EmptyResponse.Retries = 0

		fullResponse += content

		// 续写段属于同一条回复：headless 的 final 是整个文本而非最后一段。
		if continuedLengthText && !shouldContinue {
			finalResponse = fullResponse
		} else {
			finalResponse = UpdateFinalResponse(content, shouldContinue, isHeadless, finalResponse)
		}

		HandleContentDisplay(content, callbacks, isHeadless)

		toolBatch++
		outcomeBatch := toolBatch
		toolCallbacks := &StreamCallbacks{}
		if callbacks != nil {
			*toolCallbacks = *callbacks
		}
		toolCallbacks.OnTailReminder = func(toolName string, argumentsJSON string) *string {
			toolStateMu.Lock()
			defer toolStateMu.Unlock()
			notes := []string{}
			utilsModel := modelConfigToUtils(model)
			contextLimit := utils.GetModelContextLimit(utilsModel, nil)
			if note := state.ContextBudget.Reminder(&contextLimit); note != nil {
				notes = append(notes, *note)
			}
			todos, _ := tools.ReadTodoState(nil)
			loopTodos := make([]loop.Todo, 0, len(todos))
			for _, todo := range todos {
				loopTodos = append(loopTodos, loop.Todo{ID: todo.ID, Text: todo.Text, Done: todo.Done})
			}
			if note := state.TodoReminder.RecordToolResult(toolName, loopTodos); note != nil {
				notes = append(notes, *note)
			}
			if note := state.RepeatCallGuard.Record(toolName, argumentsJSON); note != nil {
				notes = append(notes, *note)
			}
			if len(notes) == 0 {
				return nil
			}
			joined := joinDoubleNewline(notes)
			return &joined
		}

		shouldReturn := HandleToolCalls(ctx, HandleToolCallsOptions{
			ToolCalls:    toolCalls,
			ChatHistory:  chatHistory,
			Content:      content,
			Callbacks:    toolCallbacks,
			IsHeadless:   isHeadless,
			IsCompacting: isCompacting,
			Usage:        usage,
			Reasoning:    &reasoning,
			Permissions:  permissionTable,
			CanDelegate:  canDelegate,
			LlmApi:       llmAPI,
			Model:        model,
			Signal:       abortCtx,
			OnToolOutcome: func(toolName string, succeeded bool, err error, details *ToolOutcomeDetails) *string {
				toolStateMu.Lock()
				defer toolStateMu.Unlock()
				if verification != nil {
					verification.Observe(toolName, succeeded, details, outcomeBatch)
				}
				errorText := ""
				if err != nil {
					errorText = err.Error()
				}
				notice := state.ToolFailures.Record(toolName, succeeded, errorText)
				if notice != nil {
					coreutil.SessionLog.Warn("Tool repeatedly failing", map[string]any{
						"tool":                notice.ToolName,
						"consecutiveFailures": notice.ConsecutiveFailures,
						"lastError":           notice.LastError,
					})
					text := i18n.T("loop.toolFailureNotice", map[string]any{
						"tool":  notice.ToolName,
						"count": notice.ConsecutiveFailures,
						"error": notice.LastError,
					})
					return &text
				}
				return nil
			},
		})

		if shouldReturn {
			return finish(loop.TerminationToolStop)
		}

		// 工具执行后校验上下文是否超限。
		postToolResult, postToolErr := HandlePostToolValidation(ctx, toolCalls, chatHistory, CompactionHelperOptions{
			Model:         model,
			LlmAPI:        llmAPI,
			IsCompacting:  isCompacting,
			IsHeadless:    isHeadless,
			Callbacks:     callbacks,
			SystemMessage: systemMessage,
			Tools:         toolDefs,
			Abort:         abortCtx,
		})
		if postToolErr != nil {
			return "", postToolErr
		}
		chatHistory = postToolResult.ChatHistory
		if postToolResult.WasCompacted {
			NoteCompaction(state)
			resetSectionBaselinesAfterCompaction(state, len(chatHistory))
		}
		postToolReductionRatio := postToolResult.ReductionRatio

		// 正常（80% 阈值）自动压缩检查
		compactionResult, normalErr := HandleNormalAutoCompaction(ctx, chatHistory, shouldContinue, CompactionHelperOptions{
			Model:         model,
			LlmAPI:        llmAPI,
			IsCompacting:  isCompacting,
			IsHeadless:    isHeadless,
			Callbacks:     callbacks,
			SystemMessage: systemMessage,
			Tools:         toolDefs,
			Abort:         abortCtx,
		})
		if normalErr != nil {
			return "", normalErr
		}
		chatHistory = compactionResult.ChatHistory
		if compactionResult.WasCompacted {
			NoteCompaction(state)
			resetSectionBaselinesAfterCompaction(state, len(chatHistory))
		}

		// 压缩只有真的删掉东西才是进展；几乎没缩短历史的一次仍花了模型调用。
		var reductionRatio *float64
		if compactionResult.ReductionRatio != nil {
			reductionRatio = compactionResult.ReductionRatio
		} else if postToolReductionRatio != nil {
			reductionRatio = postToolReductionRatio
		} else {
			reductionRatio = preAPIReductionRatio
		}
		if state.CompactionOccurred && reductionRatio != nil {
			TrackCompactionReductionHook(*reductionRatio)
		}
		// 只有真的跑了摘要的轮次才计入压缩熔断；原地裁剪不花模型调用且往往删得很少。
		compactionSummarized := preAPISummarized ||
			postToolResult.Summarized ||
			compactionResult.Summarized
		compactionWasWorthwhile := true
		if state.CompactionOccurred && compactionSummarized {
			compactionWasWorthwhile = state.Budget.RecordCompaction(reductionRatio)
		}

		// 摘要失败这么多次后上下文不会自己恢复，每次重试都在多花一次摘要调用。
		if state.CompactionOccurred && compactionSummarized && state.Budget.CompactionCircuitOpen() {
			return finish(loop.TerminationCompactionCircuitOpen)
		}

		// 把本轮计入预算：跑了工具的轮次推进了任务，只有轮数上限能在这里结束回合。
		if state.Budget.RecordStep() == loop.TurnBudgetStepsExhausted {
			return finish(loop.TerminationMaxSteps)
		}

		// 本轮压缩且即将停止时自动追加 continue：只有摘要检查点值得继续。
		autoContinueResult := HandleAutoContinuation(
			ctx,
			state.CompactionOccurred && compactionSummarized,
			shouldContinue,
			chatHistory,
			compactionWasWorthwhile,
		)
		chatHistory = autoContinueResult.ChatHistory
		shouldAutoContinue := autoContinueResult.ShouldAutoContinue

		if shouldAutoContinue {
			state.CompactionOccurred = false
		}

		if !shouldContinue && !shouldAutoContinue {
			if verification != nil {
				decision := verification.Decide()
				if decision.Kind == "failed" {
					return finish(loop.TerminationVerificationFailed)
				}
				if decision.Kind == "prompt" {
					if content := FormatTailReminder(decision.Prompt); content != "" {
						chatHistory = appendHiddenHistoryItem(ctx, chatHistory, core.ChatHistoryItem{
							Message: core.ChatMessage{Role: "user", Content: content},
							Hidden:  true,
						})
					}
					if callbacks != nil && callbacks.OnRoundBoundary != nil {
						if _, err := callbacks.OnRoundBoundary(ctx); err != nil {
							return "", err
						}
					}
					continue
				}
			}
			return finish(loop.TerminationNoToolCalls)
		}

		// 用户排队消息在此交付：工具批次已提交，追加它不会拆开批次。
		if callbacks != nil && callbacks.OnRoundBoundary != nil {
			if _, err := callbacks.OnRoundBoundary(ctx); err != nil {
				return "", err
			}
		}
	}
}

// streamError 是普通错误消息（流式循环里需要返回 error 而不能像 TS 那样 throw 任意值）。
type streamError struct{ message string }

func (e *streamError) Error() string { return e.message }

func stringPtr(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func overrideString(overrides *StreamRunOverrides, pick func(*StreamRunOverrides) string) string {
	if overrides == nil {
		return ""
	}
	return pick(overrides)
}

// nonEmptyOverride 对应 TS 里未设置的 `runOverrides?.agentType`：空串视为未设置，
// 否则顶层的每轮都会带上一个空的 agent 行维度。
func nonEmptyOverride(overrides *StreamRunOverrides, pick func(*StreamRunOverrides) string) *string {
	if overrides == nil {
		return nil
	}
	if value := pick(overrides); value != "" {
		return &value
	}
	return nil
}

func carriesInHistorySystemMessages(llmAPI apis.BaseLlmApi, modelName string) bool {
	provider, ok := llmAPI.(apis.CarriesInHistorySystemMessagesProvider)
	return ok && provider.CarriesInHistorySystemMessages(modelName)
}

func coreToolsToChatTools(coreTools []core.Tool) []utils.ChatCompletionTool {
	if len(coreTools) == 0 {
		return nil
	}
	out := make([]utils.ChatCompletionTool, 0, len(coreTools))
	for _, tool := range coreTools {
		converted := utils.ChatCompletionTool{
			Type: tool.Type,
			Function: &utils.ChatCompletionToolFunction{
				Name:        tool.Function.Name,
				Description: tool.Function.Description,
				Parameters:  tool.Function.Parameters,
			},
		}
		out = append(out, converted)
	}
	return out
}

func toolsAsAny(toolsList []utils.ChatCompletionTool) []any {
	if len(toolsList) == 0 {
		return nil
	}
	out := make([]any, 0, len(toolsList))
	for _, tool := range toolsList {
		out = append(out, tool)
	}
	return out
}

func joinLines(parts []string) string {
	result := ""
	for i, part := range parts {
		if i > 0 {
			result += "\n"
		}
		result += part
	}
	return result
}

func joinDoubleNewline(notes []string) string {
	result := ""
	for i, note := range notes {
		if i > 0 {
			result += "\n\n"
		}
		result += note
	}
	return result
}
