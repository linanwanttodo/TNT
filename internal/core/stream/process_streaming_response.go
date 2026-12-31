// 单轮流式响应处理：裁剪历史到窗口内、组装请求消息、带退避发起流、折叠分片、
// 结算用量，并区分用户中止、流提前结束与真正抛错。
//
// 来源：core/stream/processStreamingResponse.ts
package stream

import (
	"context"
	"errors"
	"math"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/cache"
	corecontext "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// NoteUnreportedRequestHook 记录一次没有用量上报的请求（core/session，batch 14）。
// shortcut: core/session（batch 14）未落盘，默认空实现。
var NoteUnreportedRequestHook = func() {}

// RecordNetworkDebugHook 把一次传输事实写入调试环（core/telemetry/debugRings.ts）。
// shortcut: core/telemetry（batch 07.4 已有其他部分），默认空实现。
var RecordNetworkDebugHook = func(key *string, fact map[string]any) {}

// ProcessStreamingResponseOptions 是 ProcessStreamingResponse 的入参。
type ProcessStreamingResponseOptions struct {
	ChatHistory                []core.ChatHistoryItem
	Model                      schemas.ModelConfig
	LlmAPI                     apis.BaseLlmApi
	Abort                      context.Context
	Callbacks                  *StreamCallbacks
	IsHeadless                 bool
	Tools                      []utils.ChatCompletionTool
	SystemMessage              string
	SystemMessageUpdates       []string
	SystemMessageUpdateAnchors []int
	EnvironmentContext         *string
	IsCompacting               bool
	CachePrefixVerdict         *cache.CachePrefixVerdict
	CachePrefixComparison      *CachePrefixComparison
	AgentType                  *string
	SessionID                  *string
	SystemPromptRewritten      bool
}

// ProcessStreamingResponseResult 是本轮流式响应的结果。
type ProcessStreamingResponseResult struct {
	Content             string
	FinalContent        string
	ToolCalls           []ToolCall
	ShouldContinue      bool
	Usage               any
	LoopDetection       *loop.LoopDetection
	Reasoning           string
	SentHistoryLength   *int
	TerminalStop        *loop.TerminalStopKind
	TerminalStopMessage *string
	FinishReason        *string
}

// anyChunkIterator 把 utils.ChunkIterator[any] 适配成 ChunkSource。
type anyChunkIterator struct {
	iterator utils.ChunkIterator[any]
}

func (a *anyChunkIterator) Next(ctx context.Context) (apis.ChatCompletionChunk, bool, error) {
	value, ok, err := a.iterator.Next(ctx)
	if err != nil || !ok {
		return apis.ChatCompletionChunk{}, false, err
	}
	chunk, _ := value.(apis.ChatCompletionChunk)
	return chunk, true, nil
}

func (a *anyChunkIterator) Close() {
	if a.iterator != nil {
		a.iterator.Close()
	}
}

// ProcessStreamingResponse 处理单轮流式响应并返回是否继续。
func ProcessStreamingResponse(ctx context.Context, options ProcessStreamingResponseOptions) (ProcessStreamingResponseResult, error) {
	model := options.Model
	llmAPI := options.LlmAPI
	if llmAPI == nil {
		return ProcessStreamingResponseResult{}, errors.New("no LLM API available for streaming response")
	}
	abortCtx := options.Abort
	if abortCtx == nil {
		abortCtx = ctx
	}
	callbacks := options.Callbacks
	isHeadless := options.IsHeadless
	tools := options.Tools
	systemMessage := options.SystemMessage
	systemMessageUpdates := options.SystemMessageUpdates
	systemMessageUpdateAnchors := options.SystemMessageUpdateAnchors
	environmentContext := options.EnvironmentContext
	isCompacting := options.IsCompacting
	cachePrefixVerdict := options.CachePrefixVerdict
	cachePrefixComparison := options.CachePrefixComparison
	agentType := options.AgentType
	sessionID := options.SessionID
	systemPromptRewritten := options.SystemPromptRewritten

	chatHistory := options.ChatHistory
	// 请求头拥有系统提示词；历史里 seeded 的首条 system 不能让请求发两遍并重复计入窗口。
	strippedLeadingSystem := len(chatHistory) > 0 && chatHistory[0].Message.Role == "system"
	if strippedLeadingSystem {
		chatHistory = chatHistory[1:]
	}

	pruned, err := PruneHistoryToContextLimit(PruneHistoryToContextLimitOptions{
		ChatHistory:          chatHistory,
		Model:                model,
		SystemMessage:        systemMessage,
		SystemMessageUpdates: systemMessageUpdates,
		EnvironmentContext:   environmentContext,
		Tools:                tools,
	})
	if err != nil {
		return ProcessStreamingResponseResult{}, err
	}
	chatHistory = pruned.ChatHistory
	if pruned.PrunedTurns > 0 && callbacks != nil && callbacks.OnSystemMessage != nil {
		callbacks.OnSystemMessage("Context window full: dropped the " + itoa(pruned.PrunedTurns) + " oldest turn(s) from this request. The newest instruction was kept.")
	}

	// 组装 OpenAI 消息：历史内更新按产生位置插入，环境快照放在第一条用户消息里。
	updates := make([]InHistoryUpdate, 0, len(systemMessageUpdates))
	for index, text := range systemMessageUpdates {
		anchor := math.MaxInt
		if index < len(systemMessageUpdateAnchors) {
			anchor = systemMessageUpdateAnchors[index]
		}
		at := anchor
		if strippedLeadingSystem && anchor > 0 && anchor < math.MaxInt {
			at = anchor - 1
		}
		updates = append(updates, InHistoryUpdate{Text: text, At: at})
	}
	openaiChatHistory := ComposeRequestMessages(ComposeRequestMessagesOptions{
		ChatHistory:        chatHistory,
		SystemMessage:      systemMessage,
		Updates:            updates,
		EnvironmentContext: environmentContext,
	})
	apiMessages := toAPIMessageParams(openaiChatHistory)

	requestStartTime := nowMs()
	var promptCacheKey *string
	if key := engine.SessionPromptCacheKey(ctx); key != nil {
		promptCacheKey = key
	} else if key := cache.CurrentPromptCacheKey(); key != nil {
		promptCacheKey = key
	}

	// 重试循环看到的事件归到本会话下：开发者面板可以把被拒/重试/静默的请求放在对应轮次旁边。
	reportTransport := func(event utils.TransportEvent) {
		statusType := "model_request_failed"
		switch event.Kind {
		case "stalled":
			statusType = "model_stream_stalled"
		case "retry":
			statusType = "model_retry_scheduled"
		}
		querySource := "main"
		if agentType != nil && *agentType != "" {
			querySource = "agent:" + *agentType
		}
		duration := nowMs() - requestStartTime
		if duration < 0 {
			duration = 0
		}
		fact := map[string]any{
			"statusType":   statusType,
			"modelId":      model.Model,
			"providerKind": model.Provider,
			"querySource":  querySource,
			"attempt":      event.Attempt,
			"maxAttempts":  event.MaxAttempts,
			"retryable":    event.Retryable,
			"errorClass":   string(event.ErrorClass),
			"statusCode":   event.StatusCode,
			"delayMs":      event.DelayMs,
			"idleMs":       event.IdleMs,
			"reason":       event.Reason,
			"message":      event.Message,
			"durationMs":   duration,
		}
		if RecordNetworkDebugHook != nil {
			RecordNetworkDebugHook(promptCacheKey, fact)
		}
	}

	params := apis.ChatCompletionCreateParams{
		Model:    model.Model,
		Messages: apiMessages,
		Stream:   true,
		Tools:    toAPITools(tools),
	}
	if model.DefaultCompletionOptions != nil {
		GetDefaultCompletionOptions(model.DefaultCompletionOptions).ApplyTo(&params)
	}
	if pruned.MaxTokens != nil {
		params.MaxTokens = pruned.MaxTokens
	}
	if promptCacheKey != nil && *promptCacheKey != "" {
		key := *promptCacheKey
		params.PromptCacheKey = &key
	}

	// 每条助手消息一个检测器：跨两条消息的重复是另一个问题，不在本检测范围。
	loopDetector := loop.NewLoopDetector(nil)
	// 累加器由流消费者改写，流中途抛错时部分答案对 catch 仍可读。
	streamState := &StreamAccumulator{
		ToolCallsMap: map[string]*ToolCall{},
		IndexToIDMap: map[int]string{},
	}

	reportTransportOption := utils.ExponentialBackoffOptions{OnTransportEvent: reportTransport}
	iterator, streamErr := utils.ChatCompletionStreamWithBackoff(
		abortCtx,
		func(callCtx context.Context, params any) (utils.ChunkIterator[any], error) {
			createParams, ok := params.(apis.ChatCompletionCreateParams)
			if !ok {
				return nil, errors.New("invalid chat completion params")
			}
			coreutil.SessionLog.Debug("Creating chat completion stream", map[string]any{
				"model":        model,
				"messageCount": len(chatHistory),
				"toolCount":    len(tools),
			})
			stream := llmAPI.ChatCompletionStream(callCtx, createParams)
			return &streamAnyChunkIterator{stream: stream}, nil
		},
		params,
		reportTransportOption,
	)

	var chunkCount int
	if streamErr == nil {
		chunkCount, streamErr = ConsumeProviderIterator(abortCtx, &anyChunkIterator{iterator: iterator}, streamState, ConsumeProviderStreamOptions{
			AbortSignal:      abortCtx,
			Callbacks:        callbacks,
			IsHeadless:       isHeadless,
			ModelName:        model.Model,
			Tools:            toAPITools(tools),
			RequestStartTime: requestStartTime,
			LoopDetector:     loopDetector,
		})
	}

	if streamErr == nil {
		responseEndTime := nowMs()
		contentSections := EstimateContentSections(EstimateContentSectionsOptions{
			SystemMessage:        systemMessage,
			SystemMessageUpdates: systemMessageUpdates,
			Tools:                tools,
			ChatHistory:          chatHistory,
			EnvironmentContext:   environmentContext,
		})
		accounting := RecordRoundAccounting(RecordRoundAccountingOptions{
			Ctx:                   ctx,
			RequestStartTime:      requestStartTime,
			ResponseEndTime:       responseEndTime,
			InputTokens:           streamState.InputTokens,
			OutputTokens:          streamState.OutputTokens,
			Model:                 model,
			Tools:                 chatCompletionToolsToAny(tools),
			FullUsage:             streamState.FullUsage,
			IsCompacting:          isCompacting,
			PromptCacheKey:        promptCacheKey,
			CachePrefixVerdict:    cachePrefixVerdict,
			CachePrefixComparison: cachePrefixComparison,
			AgentType:             agentType,
			SessionID:             sessionID,
			SystemPromptRewritten: systemPromptRewritten,
			ContentSections:       &contentSections,
			FirstTokenTime:        streamState.FirstTokenTime,
		})
		// 一次刚跑完的请求快照，供 /context 报告与 VS Code 面板共用；
		// 压缩请求自带前缀，不描述会话。
		if !isCompacting {
			contextKey := promptCacheKey
			if sessionID != nil && *sessionID != "" {
				contextKey = sessionID
			}
			utilsModel := modelConfigToUtils(model)
			contextWindow := utils.GetModelContextLimit(utilsModel, nil)
			systemTotal := contentSections.System + contentSections.HookNotes
			toolsTotal := contentSections.Tools
			conversationTotal := contentSections.Messages
			messageCount := len(chatHistory)
			measured := streamState.InputTokens
			completion := streamState.OutputTokens
			corecontext.RecordContextUsage(contextKey, corecontext.ContextUsageInput{
				ContextWindow:        &contextWindow,
				SystemPrompt:         &systemTotal,
				Tools:                &toolsTotal,
				Conversation:         &conversationTotal,
				MessageCount:         &messageCount,
				MeasuredPromptTokens: &measured,
				CompletionTokens:     &completion,
				CacheReadTokens:      accounting.CacheTokens.CacheReadTokens,
				CacheWriteTokens:     accounting.CacheTokens.CacheWriteTokens,
			})
		}
		coreutil.SessionLog.Debug("Stream complete", map[string]any{
			"chunkCount":       chunkCount,
			"responseLength":   len([]rune(streamState.AiResponse)),
			"toolCallsCount":   len(streamState.ToolCallsMap),
			"inputTokens":      streamState.InputTokens,
			"outputTokens":     streamState.OutputTokens,
			"cacheReadTokens":  accounting.CacheTokens.CacheReadTokens,
			"cacheWriteTokens": accounting.CacheTokens.CacheWriteTokens,
			"cost":             accounting.Cost,
			"duration":         responseEndTime - requestStartTime,
		})
	}

	if streamErr != nil {
		errorDuration := nowMs() - requestStartTime
		// 请求已发生且 provider 读了 prompt，只是用量随未到达的分片丢失。
		// 拒绝不算这种轮次：什么都没读，也就没丢东西。
		if !loop.IsRefusalBeforeWork(streamErr) {
			NoteUnreportedRequestHook()
		}
		StreamTelemetry.apiRequest(map[string]any{
			"model":      model.Model,
			"durationMs": errorDuration,
			"success":    false,
			"error":      streamErr.Error(),
		})

		if abortCtx.Err() != nil || errors.Is(streamErr, context.Canceled) {
			coreutil.SessionLog.Debug("Stream aborted by user")
			reasoning := streamState.ReasoningText
			return ProcessStreamingResponseResult{
				Content:        streamState.AiResponse,
				FinalContent:   streamState.AiResponse,
				ToolCalls:      nil,
				ShouldContinue: false,
				Usage:          streamState.FullUsage,
				Reasoning:      reasoning,
				FinishReason:   streamState.FinishReason,
			}, nil
		}

		// 流在终结事件前被切断不同于完整结束：报给调用方而不是抛出，让循环决定是否重试。
		stopKind := loop.ClassifyStreamError(streamErr)
		if stopKind != loop.TerminalStopOK {
			coreutil.SessionLog.Warn("Stream ended early", map[string]any{
				"kind":  stopKind,
				"error": streamErr.Error(),
			})
			message := streamErr.Error()
			return ProcessStreamingResponseResult{
				Content:             streamState.AiResponse,
				FinalContent:        streamState.AiResponse,
				ToolCalls:           nil,
				ShouldContinue:      false,
				Usage:               streamState.FullUsage,
				Reasoning:           streamState.ReasoningText,
				TerminalStop:        &stopKind,
				TerminalStopMessage: &message,
				FinishReason:        streamState.FinishReason,
			}, nil
		}
		return ProcessStreamingResponseResult{}, streamErr
	}

	// 按到达顺序取工具调用（TS 的 Map 保序）；map 遍历顺序随机，会让并行工具乱序。
	allToolCalls := make([]ToolCall, 0, len(streamState.ToolCallsMap))
	for _, id := range streamState.ToolCallOrder {
		if call, ok := streamState.ToolCallsMap[id]; ok {
			allToolCalls = append(allToolCalls, *call)
		}
	}
	if len(allToolCalls) < len(streamState.ToolCallsMap) {
		seen := make(map[string]struct{}, len(allToolCalls))
		for _, call := range allToolCalls {
			seen[call.ID] = struct{}{}
		}
		for id, call := range streamState.ToolCallsMap {
			if _, ok := seen[id]; !ok {
				allToolCalls = append(allToolCalls, *call)
			}
		}
	}
	// 校验工具调用参数完整（至少有名字）
	validToolCalls := make([]ToolCall, 0, len(allToolCalls))
	for _, tc := range allToolCalls {
		if tc.Name == "" {
			coreutil.SessionLog.Error("Incomplete tool call", "Incomplete tool call", map[string]any{
				"id":           tc.ID,
				"name":         tc.Name,
				"hasArguments": tc.Arguments != nil,
				"argumentsStr": tc.ArgumentsStr,
			})
			continue
		}
		validToolCalls = append(validToolCalls, tc)
	}

	sentHistoryLength := len(chatHistory)
	return ProcessStreamingResponseResult{
		Content:           streamState.AiResponse,
		FinalContent:      streamState.AiResponse,
		ToolCalls:         validToolCalls,
		ShouldContinue:    len(validToolCalls) > 0,
		Usage:             streamState.FullUsage,
		LoopDetection:     loopDetector.Finish(),
		Reasoning:         streamState.ReasoningText,
		SentHistoryLength: &sentHistoryLength,
		FinishReason:      streamState.FinishReason,
	}, nil
}

// streamAnyChunkIterator 把通道式 apis.Stream 适配成 utils.ChunkIterator[any]。
type streamAnyChunkIterator struct {
	stream  apis.Stream[apis.ChatCompletionChunk]
	errRead bool
	err     error
}

func (s *streamAnyChunkIterator) Next(ctx context.Context) (any, bool, error) {
	for {
		select {
		case <-ctx.Done():
			return nil, false, ctx.Err()
		case chunk, ok := <-s.stream.Ch:
			if !ok {
				if s.stream.Err != nil && !s.errRead {
					s.errRead = true
					s.err = <-s.stream.Err
				}
				if s.err != nil {
					return nil, false, s.err
				}
				return nil, false, nil
			}
			return chunk, true, nil
		}
	}
}

func (s *streamAnyChunkIterator) Close() {}

func toAPITools(toolList []utils.ChatCompletionTool) []apis.ChatCompletionTool {
	if len(toolList) == 0 {
		return nil
	}
	// utils.ChatCompletionTool 与 apis.ChatCompletionTool 形状不同（函数体字段类型），
	// 这里按同一 OpenAI 线协议做直接映射。
	out := make([]apis.ChatCompletionTool, 0, len(toolList))
	for _, tool := range toolList {
		converted := apis.ChatCompletionTool{Type: tool.Type}
		if tool.Function != nil {
			converted.Function.Name = tool.Function.Name
			converted.Function.Description = tool.Function.Description
			converted.Function.Parameters = tool.Function.Parameters
		}
		out = append(out, converted)
	}
	return out
}

func chatCompletionToolsToAny(toolList []utils.ChatCompletionTool) []any {
	if len(toolList) == 0 {
		return nil
	}
	out := make([]any, 0, len(toolList))
	for _, tool := range toolList {
		out = append(out, tool)
	}
	return out
}
