// finish_reason: "length" 轮次的含义与恢复：纯文本续写（有界），
// 截断的工具调用不执行而是写入合成失败结果让模型重发，预算用尽则如实标注截断。
//
// 来源：core/stream/lengthRecovery.ts
package stream

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// MaxLengthTextContinuations 是文本续写次数上限。
const MaxLengthTextContinuations = 3

// MaxLengthToolRetries 是截断工具调用重发次数上限。
const MaxLengthToolRetries = 3

// LengthRecoveryKind 是长度恢复动作种类。
type LengthRecoveryKind string

const (
	LengthRecoveryNone         LengthRecoveryKind = "none"
	LengthRecoveryContinueText LengthRecoveryKind = "continue_text"
	LengthRecoveryVoidTools    LengthRecoveryKind = "void_tool_calls"
	LengthRecoveryExhausted    LengthRecoveryKind = "exhausted"
)

// LengthRecovery 是长度恢复判定。
type LengthRecovery struct {
	Kind          LengthRecoveryKind
	Attempt       int
	WithToolCalls bool
}

// LengthRecoveryState 是本轮已用的长度恢复次数。
type LengthRecoveryState struct {
	TextContinuations int
	ToolRetries       int
}

// CreateLengthRecoveryState 创建零计数状态。
func CreateLengthRecoveryState() LengthRecoveryState {
	return LengthRecoveryState{}
}

var lengthFinishReasons = map[string]bool{
	"length":            true,
	"max_tokens":        true,
	"max-tokens":        true,
	"max_output_tokens": true,
	"model_length":      true,
}

// IsLengthFinishReason 判断 finish reason 是否表示输出预算用尽。
func IsLengthFinishReason(finishReason *string) bool {
	return finishReason != nil && lengthFinishReasons[*finishReason]
}

// ClassifyLengthFinish 判定本轮长度截断的恢复动作。
func ClassifyLengthFinish(finishReason *string, toolCallCount int, state *LengthRecoveryState) LengthRecovery {
	if !IsLengthFinishReason(finishReason) {
		return LengthRecovery{Kind: LengthRecoveryNone}
	}
	if toolCallCount > 0 {
		if state.ToolRetries < MaxLengthToolRetries {
			return LengthRecovery{Kind: LengthRecoveryVoidTools, Attempt: state.ToolRetries + 1}
		}
		return LengthRecovery{Kind: LengthRecoveryExhausted, WithToolCalls: true}
	}
	if state.TextContinuations < MaxLengthTextContinuations {
		return LengthRecovery{Kind: LengthRecoveryContinueText, Attempt: state.TextContinuations + 1}
	}
	return LengthRecovery{Kind: LengthRecoveryExhausted}
}

// LengthContinuationInstruction 是续写指令：以 user 角色发送（唯一所有 provider 都接受的中段角色），
// 明说自己是合成消息，留在历史里，之后由压缩随整轮摘要掉。
const LengthContinuationInstruction = "[System notice] Your previous reply was cut off at the output token " +
	"limit. Continue exactly where you stopped, without repeating what you " +
	"already wrote and without restarting. Keep the continuation concise: take " +
	"one small step at a time, avoid long explanations, and write large files " +
	"or command output in smaller chunks across multiple tool calls. If you " +
	"were about to call a tool, emit the complete tool call now."

// LengthContinuationNotice 是续写时给用户的提示。
func LengthContinuationNotice(attempt int) string {
	return fmt.Sprintf("The reply reached the output token limit. Continuing it (attempt %d).", attempt)
}

// LengthToolRetryNotice 是截断工具调用未执行时给用户的提示。
func LengthToolRetryNotice(attempt int) string {
	return fmt.Sprintf("The reply reached the output token limit while writing a tool call. The incomplete call was not run; asking the model to resend it (attempt %d).", attempt)
}

// LengthToolVoidResult 是截断工具调用的合成失败结果。
const LengthToolVoidResult = "Error: this tool call was not executed. The response hit the output " +
	"token limit while the call was being written, so its arguments may be " +
	"truncated. Re-emit the complete tool call; keep arguments as short as " +
	"the task allows, or split the work into smaller calls."

// LengthTruncationNotice 是恢复预算耗尽后的截断说明。
func LengthTruncationNotice(attempts int) string {
	return fmt.Sprintf("Response truncated: the output token limit was reached and %d continuation attempt(s) did not finish it. The text above is incomplete.", attempts)
}

// AppendLengthContinuation 把合成续写指令追加到实时历史。
func AppendLengthContinuation(ctx context.Context, chatHistory []core.ChatHistoryItem) []core.ChatHistoryItem {
	if services, ok := engine.TryEngineServices(ctx); ok && services.ChatHistory != nil && services.ChatHistory.IsReady() {
		services.ChatHistory.AddUserMessage(LengthContinuationInstruction)
		return services.ChatHistory.GetHistory()
	}
	return append(chatHistory, core.ChatHistoryItem{
		Message: core.ChatMessage{Role: "user", Content: LengthContinuationInstruction},
	})
}

// VoidTruncatedToolCallsOptions 是 VoidTruncatedToolCalls 的入参。
type VoidTruncatedToolCallsOptions struct {
	ToolCalls   []ToolCall
	ChatHistory []core.ChatHistoryItem
	Content     string
	Usage       any
	Reasoning   *string
}

// VoidTruncatedToolCalls 记录被截断轮次的工具调用而不执行：助手消息保留调用，
// 每个调用配一条合成失败结果（既满足配对要求又是重发指令）。
func VoidTruncatedToolCalls(ctx context.Context, options VoidTruncatedToolCallsOptions) []core.ChatHistoryItem {
	toolCalls := options.ToolCalls
	names := make([]string, 0, len(toolCalls))
	for _, tc := range toolCalls {
		names = append(names, tc.Name)
	}
	coreutil.SessionLog.Warn("Voiding tool calls from a length-truncated response", map[string]any{
		"toolCalls": names,
	})

	rawArguments := func(tc ToolCall) string {
		if tc.ArgumentsStr != "" {
			return tc.ArgumentsStr
		}
		if tc.Arguments == nil {
			return "{}"
		}
		encoded, err := json.Marshal(tc.Arguments)
		if err != nil {
			return "{}"
		}
		return string(encoded)
	}

	chatToolCalls := make([]core.ToolCallDelta, 0, len(toolCalls))
	for _, tc := range toolCalls {
		chatToolCalls = append(chatToolCalls, core.ToolCallDelta{
			ID:   tc.ID,
			Type: "function",
			Function: &core.ToolCallFunction{
				Name:      tc.Name,
				Arguments: rawArguments(tc),
			},
		})
	}

	if services, ok := engine.TryEngineServices(ctx); ok && services.ChatHistory != nil && services.ChatHistory.IsReady() {
		services.ChatHistory.AddAssistantMessage(options.Content, chatToolCalls, options.Usage, stringValue(options.Reasoning))
		for _, tc := range toolCalls {
			services.ChatHistory.AddToolResult(tc.ID, LengthToolVoidResult, "errored")
		}
		return services.ChatHistory.GetHistory()
	}

	toolCallStates := make([]core.ToolCallState, 0, len(toolCalls))
	for _, tc := range toolCalls {
		toolCallStates = append(toolCallStates, core.ToolCallState{
			ToolCallID: tc.ID,
			ToolCall: core.ToolCall{
				ID:   tc.ID,
				Type: "function",
				Function: core.ToolCallFunction{
					Name:      tc.Name,
					Arguments: rawArguments(tc),
				},
			},
			Status:     "errored",
			ParsedArgs: tc.Arguments,
			Output: []core.ContextItem{{
				Content:     LengthToolVoidResult,
				Name:        "Tool Result",
				Description: "Tool execution result",
			}},
		})
	}
	message := core.ChatMessage{
		Role:      "assistant",
		Content:   options.Content,
		ToolCalls: chatToolCalls,
	}
	item := coreutil.CreateHistoryItem(message, []core.ContextItemWithID{}, toolCallStates)
	if options.Reasoning != nil && trimText(*options.Reasoning) != "" {
		reasoning := utils.CompletedReasoning(*options.Reasoning, nowMs())
		item.Reasoning = &reasoning
	}
	return append(options.ChatHistory, item)
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func trimText(value string) string {
	for len(value) > 0 && (value[0] == ' ' || value[0] == '\t' || value[0] == '\n' || value[0] == '\r') {
		value = value[1:]
	}
	for len(value) > 0 {
		last := value[len(value)-1]
		if last != ' ' && last != '\t' && last != '\n' && last != '\r' {
			break
		}
		value = value[:len(value)-1]
	}
	return value
}
