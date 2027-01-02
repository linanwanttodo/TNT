// 流式回调与执行：把增量文本/推理节流后交给界面覆盖层（不写历史），
// 在完成时落成助手消息，并驱动一轮引擎对话。
//
// 来源：extensions/cli/src/ui/hooks/useChat.stream.helpers.ts
package hooks

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/cli/session"
	"github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	coreSession "github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// StreamRenderIntervalMs 是实时答案的最快重绘间隔（60 毫秒）。
const StreamRenderIntervalMs = 60

// CreateStreamCallbacksOptions 是流式回调的创建参数。
type CreateStreamCallbacksOptions struct {
	SetChatHistory             SetChatHistory
	SetActivePermissionRequest func(request *ActivePermissionRequest)
	LlmApi                     apis.BaseLlmApi
	Model                      *schemas.ModelConfig
	// OnAssistantText 接收每轮最终助手文本（供 Stop hook）。
	OnAssistantText func(text string)
	// OnStreamingText 接收进行中的答案（轮次文本完成时传 nil）。
	// 分片不碰历史：那里的每次写入都会持久化会话，实时文本由这个覆盖层渲染。
	OnStreamingText func(text *string)
	// OnStreamingReasoning 接收进行中的推理（本轮推理完成时传 nil）。
	OnStreamingReasoning func(text *string)
}

// StreamCallbacksBundle 是流式回调集合；对应 TS createStreamCallbacks 的返回值。
type StreamCallbacksBundle struct {
	options CreateStreamCallbacksOptions

	mu                      sync.Mutex
	pendingStreamText       *string
	streamFlushTimer        *time.Timer
	pendingReasoning        *string
	roundReasoning          string
	completedRoundReasoning string
	reasoningFlushTimer     *time.Timer
	closed                  bool
}

// runAgentTurnFn 是测试注入点（对应 TS 测试 mock streamChatResponse）。
var runAgentTurnFn = coreSession.RunAgentTurn

// CreateStreamCallbacks 创建聊天响应的流式回调。
func CreateStreamCallbacks(options CreateStreamCallbacksOptions) *StreamCallbacksBundle {
	return &StreamCallbacksBundle{options: options}
}

func (b *StreamCallbacksBundle) syncStreamingActiveLocked() {
	active := b.pendingStreamText != nil || b.pendingReasoning != nil
	utils.SetStreamingRenderActive(active)
}

func (b *StreamCallbacksBundle) flushStreamText() {
	b.mu.Lock()
	b.streamFlushTimer = nil
	text := b.pendingStreamText
	b.mu.Unlock()
	if b.options.OnStreamingText != nil {
		if text == nil {
			b.options.OnStreamingText(nil)
		} else {
			value := *text
			b.options.OnStreamingText(&value)
		}
	}
}

func (b *StreamCallbacksBundle) clearStreamOverlay() {
	b.mu.Lock()
	b.pendingStreamText = nil
	if b.streamFlushTimer != nil {
		b.streamFlushTimer.Stop()
		b.streamFlushTimer = nil
	}
	b.mu.Unlock()
	if b.options.OnStreamingText != nil {
		b.options.OnStreamingText(nil)
	}
	b.mu.Lock()
	b.syncStreamingActiveLocked()
	b.mu.Unlock()
}

func (b *StreamCallbacksBundle) flushReasoning() {
	b.mu.Lock()
	b.reasoningFlushTimer = nil
	reasoning := b.pendingReasoning
	b.mu.Unlock()
	if b.options.OnStreamingReasoning != nil {
		if reasoning == nil {
			b.options.OnStreamingReasoning(nil)
		} else {
			value := *reasoning
			b.options.OnStreamingReasoning(&value)
		}
	}
}

func (b *StreamCallbacksBundle) clearReasoningOverlay() {
	b.mu.Lock()
	b.pendingReasoning = nil
	if b.reasoningFlushTimer != nil {
		b.reasoningFlushTimer.Stop()
		b.reasoningFlushTimer = nil
	}
	b.mu.Unlock()
	if b.options.OnStreamingReasoning != nil {
		b.options.OnStreamingReasoning(nil)
	}
	b.mu.Lock()
	b.syncStreamingActiveLocked()
	b.mu.Unlock()
}

// Close 停止挂起的定时器（测试/收尾清理）。
func (b *StreamCallbacksBundle) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	if b.streamFlushTimer != nil {
		b.streamFlushTimer.Stop()
		b.streamFlushTimer = nil
	}
	if b.reasoningFlushTimer != nil {
		b.reasoningFlushTimer.Stop()
		b.reasoningFlushTimer = nil
	}
}

// OnContent 累积流式文本增量，并按节流间隔刷新覆盖层。
func (b *StreamCallbacksBundle) OnContent(text string) {
	if b.options.OnStreamingText == nil {
		return
	}
	b.mu.Lock()
	if b.pendingStreamText == nil {
		value := text
		b.pendingStreamText = &value
	} else {
		*b.pendingStreamText += text
	}
	utils.SetStreamingRenderActive(true)
	if b.streamFlushTimer == nil {
		interval := time.Duration(utils.StreamRenderIntervalMs(StreamRenderIntervalMs)) * time.Millisecond
		b.streamFlushTimer = time.AfterFunc(interval, b.flushStreamText)
	}
	b.mu.Unlock()
}

// OnReasoning 累积推理增量，并按节流间隔刷新覆盖层。
func (b *StreamCallbacksBundle) OnReasoning(text string) {
	b.mu.Lock()
	b.roundReasoning += text
	if b.options.OnStreamingReasoning == nil {
		b.mu.Unlock()
		return
	}
	if b.pendingReasoning == nil {
		value := text
		b.pendingReasoning = &value
	} else {
		*b.pendingReasoning += text
	}
	utils.SetStreamingRenderActive(true)
	if b.reasoningFlushTimer == nil {
		interval := time.Duration(utils.StreamRenderIntervalMs(StreamRenderIntervalMs)) * time.Millisecond
		b.reasoningFlushTimer = time.AfterFunc(interval, b.flushReasoning)
	}
	b.mu.Unlock()
}

// OnReasoningComplete 本轮推理结束（每轮都会触发，包括只调用工具的轮次）。
// 本轮推理交给同轮后续的内容完成，并在这里清空，工具轮不会把它泄漏到下一轮。
func (b *StreamCallbacksBundle) OnReasoningComplete() {
	b.mu.Lock()
	b.completedRoundReasoning = b.roundReasoning
	b.roundReasoning = ""
	b.mu.Unlock()
	b.clearReasoningOverlay()
}

// GetAccumulated 返回本轮尚未写入历史的覆盖层内容（被中断的轮次要记录它）。
func (b *StreamCallbacksBundle) GetAccumulated() Accumulated {
	b.mu.Lock()
	defer b.mu.Unlock()
	text := ""
	if b.pendingStreamText != nil {
		text = *b.pendingStreamText
	}
	reasoning := b.roundReasoning
	if b.pendingReasoning != nil && *b.pendingReasoning != "" {
		reasoning = *b.pendingReasoning
	}
	return Accumulated{Text: text, Reasoning: reasoning}
}

// OnContentComplete 在一轮内容完成时落成助手消息并触发标题生成。
func (b *StreamCallbacksBundle) OnContentComplete(content string) {
	b.mu.Lock()
	reasoning := b.completedRoundReasoning
	if reasoning == "" {
		reasoning = b.roundReasoning
	}
	b.roundReasoning = ""
	b.completedRoundReasoning = ""
	b.mu.Unlock()
	svc := services.Services.ChatHistory
	useService := svc != nil && svc.IsInitialized()
	if content != "" && b.options.OnStreamingText != nil {
		// 先把最终文本钉到覆盖层；界面层会保留它直到历史带上同内容的消息，避免闪出一帧空白。
		value := content
		b.options.OnStreamingText(&value)
	}
	b.clearStreamOverlay()
	b.clearReasoningOverlay()
	if content != "" && b.options.OnAssistantText != nil {
		b.options.OnAssistantText(content)
	}

	// 不通过服务添加助手消息；handleToolCalls 是唯一写入者。
	// 服务未就绪（单元测试）时只更新本地状态。
	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				util.Logger.Error("Failed to update chat history", map[string]any{"error": recovered})
			}
		}()
		if !useService && content != "" && b.options.SetChatHistory != nil {
			b.options.SetChatHistory(func(prev []core.ChatHistoryItem) []core.ChatHistoryItem {
				next := make([]core.ChatHistoryItem, 0, len(prev)+1)
				next = append(next, prev...)
				item := core.ChatHistoryItem{
					ContextItems: []core.ContextItemWithID{},
					Message: core.ChatMessage{
						Role:    "assistant",
						Content: content,
					},
				}
				if strings.TrimSpace(reasoning) != "" {
					completed := coreutils.CompletedReasoning(reasoning, time.Now().UnixMilli())
					item.Reasoning = &completed
				}
				next = append(next, item)
				return next
			})
		}
	}()

	if content != "" && b.options.LlmApi != nil && b.options.Model != nil {
		current := coreSession.GetCurrentSession()
		session.TitleSessionIfUntitled(context.Background(), session.TitleSessionOptions{
			Session:           &current,
			AssistantResponse: content,
			LlmAPI:            b.options.LlmApi,
			Model:             *b.options.Model,
		})
	}
}

// serviceReady 判断 ChatHistoryService 是否就绪。
func serviceReady() bool {
	svc := services.Services.ChatHistory
	return svc != nil && svc.IsInitialized()
}

// OnToolStart 在服务未就绪时于本地创建代表工具调用的助手消息。
func (b *StreamCallbacksBundle) OnToolStart(toolName string, toolArgs any) {
	if serviceReady() {
		return
	}
	if b.options.SetChatHistory == nil {
		return
	}
	arguments, _ := json.Marshal(toolArgs)
	if arguments == nil {
		arguments = []byte("{}")
	}
	b.options.SetChatHistory(func(prev []core.ChatHistoryItem) []core.ChatHistoryItem {
		newHistory := append([]core.ChatHistoryItem{}, prev...)
		toolCallID := fmt.Sprintf("tool_%d_%s", time.Now().UnixMilli(), randomBase36(13))
		argumentsText := string(arguments)
		toolCall := core.ToolCall{
			ID:   toolCallID,
			Type: "function",
			Function: core.ToolCallFunction{
				Name:      toolName,
				Arguments: argumentsText,
			},
		}
		toolCallState := core.ToolCallState{
			ToolCallID: toolCallID,
			ToolCall:   toolCall,
			Status:     "calling",
			ParsedArgs: toolArgs,
		}
		newHistory = append(newHistory, core.ChatHistoryItem{
			Message: core.ChatMessage{
				Role:    "assistant",
				Content: "",
				ToolCalls: []core.ToolCallDelta{{
					ID:       toolCallID,
					Type:     "function",
					Function: &core.ToolCallFunction{Name: toolName, Arguments: argumentsText},
				}},
			},
			ContextItems:   []core.ContextItemWithID{},
			ToolCallStates: []core.ToolCallState{toolCallState},
		})
		return newHistory
	})
}

// OnToolResult 在服务未就绪时更新本地工具状态。
func (b *StreamCallbacksBundle) OnToolResult(result, toolName string, status core.ToolStatus) {
	if serviceReady() {
		return
	}
	if b.options.SetChatHistory == nil {
		return
	}
	b.options.SetChatHistory(func(prev []core.ChatHistoryItem) []core.ChatHistoryItem {
		newHistory := append([]core.ChatHistoryItem{}, prev...)
		for index := len(newHistory) - 1; index >= 0; index-- {
			item := &newHistory[index]
			if len(item.ToolCallStates) == 0 {
				continue
			}
			for stateIndex := range item.ToolCallStates {
				state := &item.ToolCallStates[stateIndex]
				if state.ToolCall.Function.Name == toolName && (state.Status == "calling" || state.Status == "generated") {
					state.Status = status
					state.Output = []core.ContextItem{{
						Content:     result,
						Name:        i18n.T("uiHooks.toolResultName", map[string]any{"name": toolName}),
						Description: i18n.T("uiHooks.toolResultDesc", nil),
					}}
					return newHistory
				}
			}
		}
		return newHistory
	})
}

// OnToolError 在服务未就绪时更新本地工具错误状态或追加系统错误。
func (b *StreamCallbacksBundle) OnToolError(errorText string, toolName ...string) {
	if serviceReady() {
		return
	}
	if b.options.SetChatHistory == nil {
		return
	}
	name := ""
	if len(toolName) > 0 {
		name = toolName[0]
	}
	b.options.SetChatHistory(func(prev []core.ChatHistoryItem) []core.ChatHistoryItem {
		newHistory := append([]core.ChatHistoryItem{}, prev...)
		if name != "" {
			for index := len(newHistory) - 1; index >= 0; index-- {
				item := &newHistory[index]
				if len(item.ToolCallStates) == 0 {
					continue
				}
				for stateIndex := range item.ToolCallStates {
					state := &item.ToolCallStates[stateIndex]
					if state.ToolCall.Function.Name == name && (state.Status == "calling" || state.Status == "generated") {
						state.Status = "errored"
						state.Output = []core.ContextItem{{
							Content:     errorText,
							Name:        i18n.T("uiHooks.toolErrorName", map[string]any{"name": name}),
							Description: i18n.T("uiHooks.toolErrorDesc", nil),
						}}
						return newHistory
					}
				}
			}
			return newHistory
		}
		newHistory = append(newHistory, core.ChatHistoryItem{
			Message:      core.ChatMessage{Role: "system", Content: errorText},
			ContextItems: []core.ContextItemWithID{},
		})
		return newHistory
	})
}

// toolHasDynamicEvaluation 判断工具是否有动态策略评估（evaluateToolCallPolicy）。
func toolHasDynamicEvaluation(toolName string) bool {
	for _, candidate := range tools.AllBuiltInTools() {
		if candidate != nil && candidate.Name == toolName && candidate.EvaluateToolCallPolicy != nil {
			return true
		}
	}
	return false
}

// OnToolPermissionRequest 记录等待回答的权限请求。
func (b *StreamCallbacksBundle) OnToolPermissionRequest(toolName string, toolArgs any, requestID string, preview ...[]core.PermissionPreview) {
	if b.options.SetActivePermissionRequest == nil {
		return
	}
	var previewItems []core.PermissionPreview
	if len(preview) > 0 {
		previewItems = preview[0]
	}
	b.options.SetActivePermissionRequest(&ActivePermissionRequest{
		ToolName:             toolName,
		ToolArgs:             toolArgs,
		RequestID:            requestID,
		ToolCallPreview:      previewItems,
		HasDynamicEvaluation: toolHasDynamicEvaluation(toolName),
	})
}

// OnSystemMessage 输出系统消息。
func (b *StreamCallbacksBundle) OnSystemMessage(message string) {
	func() {
		defer func() { _ = recover() }()
		svc := services.Services.ChatHistory
		if svc != nil && svc.IsInitialized() {
			svc.AddSystemMessage(message)
			return
		}
		if b.options.SetChatHistory != nil {
			b.options.SetChatHistory(appendSystemItem(message))
		}
	}()
}

// OnTurnTerminated 在轮次因步数上限或停滞被截断时补充说明。
func (b *StreamCallbacksBundle) OnTurnTerminated(_ loop.TerminationReason, detail *stream.TurnTerminatedDetail) {
	if detail == nil || detail.Notice == nil || *detail.Notice == "" {
		return
	}
	notice := *detail.Notice
	func() {
		defer func() { _ = recover() }()
		svc := services.Services.ChatHistory
		if svc != nil && svc.IsInitialized() {
			svc.AddSystemMessage(notice)
			return
		}
		if b.options.SetChatHistory != nil {
			b.options.SetChatHistory(appendSystemItem(notice))
		}
	}()
}

// StreamCallbacks 把 bundle 转成引擎回调面。
func (b *StreamCallbacksBundle) StreamCallbacks() *stream.StreamCallbacks {
	return &stream.StreamCallbacks{
		OnContent:           b.OnContent,
		OnReasoning:         b.OnReasoning,
		OnReasoningComplete: b.OnReasoningComplete,
		OnContentComplete:   b.OnContentComplete,
		OnToolStart: func(toolName string, toolArgs any, _ string) {
			b.OnToolStart(toolName, toolArgs)
		},
		OnToolResult: func(result, toolName string, status core.ToolStatus, _ string, _ any) {
			b.OnToolResult(result, toolName, status)
		},
		OnToolError: func(errText, toolName string) {
			b.OnToolError(errText, toolName)
		},
		OnToolPermissionRequest: func(toolName string, toolArgs any, requestID string, preview []core.PermissionPreview, _ *stream.ToolPermissionRequestDetails) {
			b.OnToolPermissionRequest(toolName, toolArgs, requestID, preview)
		},
		OnSystemMessage:  b.OnSystemMessage,
		OnTurnTerminated: b.OnTurnTerminated,
	}
}

// ExecuteStreamingOptions 是流式执行参数。
type ExecuteStreamingOptions struct {
	ChatHistory            []core.ChatHistoryItem
	Model                  *schemas.ModelConfig
	LlmApi                 apis.BaseLlmApi
	Controller             *InterruptController
	StreamCallbacks        *stream.StreamCallbacks
	CurrentCompactionIndex *int
	// MaxSteps 是本次轮次允许的模型轮数；nil 表示不设上限。
	MaxSteps *int
}

// ExecuteStreaming 驱动一轮流式对话响应。
func ExecuteStreaming(options ExecuteStreamingOptions) error {
	if options.Model == nil || options.LlmApi == nil {
		return nil
	}
	var turnBudgetLimits *loop.TurnBudgetLimits
	if options.MaxSteps != nil {
		turnBudgetLimits = &loop.TurnBudgetLimits{MaxSteps: options.MaxSteps}
	}
	ctx := context.Background()
	if options.Controller != nil {
		ctx = options.Controller.Context()
	}

	var historyForLLM []core.ChatHistoryItem
	if options.CurrentCompactionIndex != nil {
		historyForLLM = coreSession.RequestHistory(compaction.GetHistoryForLLM(options.ChatHistory, options.CurrentCompactionIndex))
	} else {
		historyForLLM = coreSession.RequestHistory(options.ChatHistory)
	}
	_, err := runAgentTurnFn(coreSession.AgentTurnOptions{
		ChatHistory:      historyForLLM,
		Model:            *options.Model,
		LLMAPI:           options.LlmApi,
		Context:          ctx,
		Callbacks:        options.StreamCallbacks,
		TurnBudgetLimits: turnBudgetLimits,
	})
	return err
}
