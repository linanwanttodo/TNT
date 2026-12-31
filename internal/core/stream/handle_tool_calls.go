// 工具调用落盘与执行：没有工具调用时只写助手消息；有调用时写带调用的助手消息，
// 预处理错误作为对应调用的工具结果，再执行合法调用并把结果写回历史。
//
// 来源：core/stream/handleToolCalls.ts
package stream

import (
	"context"
	"encoding/json"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/tools/selection"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// GetRequestTools 是工具选择策略的重导出（流式引擎与 mock 已经通过本模块引用它）。
var GetRequestTools = selection.GetRequestTools

// HandleToolCallsOptions 是 HandleToolCalls 的入参。
type HandleToolCallsOptions struct {
	Usage         any
	LlmApi        any
	Model         any
	Signal        context.Context
	Callbacks     *StreamCallbacks
	Reasoning     *string
	OnToolOutcome ToolOutcomeHandler
	// Permissions 是要执行的权限表；未设置时使用进程级策略。
	Permissions  *permissions.ToolPermissions
	Content      string
	ToolCalls    []ToolCall
	ChatHistory  []core.ChatHistoryItem
	IsHeadless   bool
	IsCompacting bool
	CanDelegate  bool
}

func contextWindowOf(model any) *int {
	if model == nil {
		return nil
	}
	modelConfig, ok := toUtilsModelConfig(model)
	if !ok {
		return nil
	}
	limit := utils.GetModelContextLimit(modelConfig, nil)
	return &limit
}

func mustJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

func chatToolCallsFrom(toolCalls []ToolCall) []core.ToolCallDelta {
	converted := make([]core.ToolCallDelta, 0, len(toolCalls))
	for _, tc := range toolCalls {
		converted = append(converted, core.ToolCallDelta{
			ID:   tc.ID,
			Type: "function",
			Function: &core.ToolCallFunction{
				Name:      tc.Name,
				Arguments: mustJSON(tc.Arguments),
			},
		})
	}
	return converted
}

// HandleToolCalls 提交本轮的助手消息与工具调用；返回 true 表示本轮应停止。
func HandleToolCalls(ctx context.Context, options HandleToolCallsOptions) bool {
	var chatHistorySvc engine.ChatHistoryPort
	if services, ok := engine.TryEngineServices(ctx); ok {
		chatHistorySvc = services.ChatHistory
	}
	useService := chatHistorySvc != nil && chatHistorySvc.IsReady()
	reasoning := stringValue(options.Reasoning)

	if len(options.ToolCalls) == 0 {
		if options.Content != "" || reasoning != "" {
			if useService && !options.IsCompacting {
				chatHistorySvc.AddAssistantMessage(options.Content, nil, options.Usage, reasoning)
			} else {
				message := core.ChatMessage{Role: "assistant", Content: options.Content}
				if usage, ok := options.Usage.(core.Usage); ok {
					message.Usage = &usage
				} else if usage, ok := options.Usage.(*core.Usage); ok {
					message.Usage = usage
				}
				item := coreutil.CreateHistoryItem(message, []core.ContextItemWithID{})
				if trimText(reasoning) != "" {
					completed := utils.CompletedReasoning(reasoning, nowMs())
					item.Reasoning = &completed
				}
				options.ChatHistory = append(options.ChatHistory, item)
			}
		}
		return false
	}

	chatToolCalls := chatToolCallsFrom(options.ToolCalls)
	toolCallStates := make([]core.ToolCallState, 0, len(options.ToolCalls))
	for _, tc := range options.ToolCalls {
		toolCallStates = append(toolCallStates, core.ToolCallState{
			ToolCallID: tc.ID,
			ToolCall: core.ToolCall{
				ID:   tc.ID,
				Type: "function",
				Function: core.ToolCallFunction{
					Name:      tc.Name,
					Arguments: mustJSON(tc.Arguments),
				},
			},
			Status:     "generated",
			ParsedArgs: tc.Arguments,
		})
	}

	assistantMessage := core.ChatMessage{
		Role:      "assistant",
		Content:   options.Content,
		ToolCalls: chatToolCalls,
	}

	if useService {
		// 注意：传给服务的是 ChatCompletion 形态的 toolCalls，不是内部 ToolCall 数组。
		chatHistorySvc.AddAssistantMessage(options.Content, chatToolCalls, options.Usage, reasoning)
	} else {
		message := assistantMessage
		if usage, ok := options.Usage.(core.Usage); ok {
			message.Usage = &usage
		} else if usage, ok := options.Usage.(*core.Usage); ok {
			message.Usage = usage
		}
		item := coreutil.CreateHistoryItem(message, []core.ContextItemWithID{}, toolCallStates)
		if trimText(reasoning) != "" {
			completed := utils.CompletedReasoning(reasoning, nowMs())
			item.Reasoning = &completed
		}
		options.ChatHistory = append(options.ChatHistory, item)
	}

	// 先预处理工具调用
	preprocessed := PreprocessStreamedToolCalls(ctx, options.IsHeadless, options.ToolCalls, options.Callbacks, options.CanDelegate)

	// 预处理错误写进助手消息的工具状态（不是独立历史项，否则会出现重复 tool_result）。
	for _, errorEntry := range preprocessed.ErrorChatEntries {
		errorContent := coreutil.StripImages(errorEntry.Content)
		if useService {
			chatHistorySvc.AddToolResult(errorEntry.ToolCallID, errorContent, "errored")
		} else {
			// 仅在服务不可用时回退：更新本地工具状态
			lastAssistantIndex := -1
			for i := len(options.ChatHistory) - 1; i >= 0; i-- {
				if options.ChatHistory[i].Message.Role == "assistant" && len(options.ChatHistory[i].ToolCallStates) > 0 {
					lastAssistantIndex = i
					break
				}
			}
			if lastAssistantIndex >= 0 {
				for i := range options.ChatHistory[lastAssistantIndex].ToolCallStates {
					state := &options.ChatHistory[lastAssistantIndex].ToolCallStates[i]
					if state.ToolCallID == errorEntry.ToolCallID {
						state.Status = "errored"
						state.Output = []core.ContextItem{{
							Content:     errorContent,
							Name:        "Tool Result",
							Description: "Tool execution result",
						}}
					}
				}
			}
		}
	}

	// 执行合法的预处理调用；结果通过历史服务写回。
	execution := &ToolExecutionOptions{
		Permissions:   options.Permissions,
		AutoContext:   &AutoContext{LlmAPI: options.LlmApi, Model: options.Model, History: options.ChatHistory},
		Signal:        options.Signal,
		ContextWindow: contextWindowOf(options.Model),
	}
	executed := ExecuteStreamedToolCalls(
		ctx,
		preprocessed.PreprocessedCalls,
		options.Callbacks,
		options.IsHeadless,
		options.OnToolOutcome,
		execution,
	)

	if executed.StopStream {
		// 用户选择"拒绝并停止"：本轮到此结束，不再有下一轮。
		return true
	}
	if options.IsHeadless && executed.HasRejection {
		coreutil.SessionLog.Debug("Tool call rejected in headless mode - returning current content")
		return true
	}
	return false
}
