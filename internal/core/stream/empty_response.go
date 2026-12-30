// 空回复轮次的含义：内容过滤（重试无用）、只有推理（轻推一次）、
// 声明了工具调用却没送到（要求重发）、干净的 stop 但什么都没回（上游抖动，可重试）、
// 无法识别的 finish reason（不盲目重试，如实报告）。
//
// 来源：core/stream/emptyResponse.ts
package stream

import (
	"fmt"
	"strings"
)

// EmptyResponseKind 是空回复分类。
type EmptyResponseKind string

const (
	EmptyResponseContentFilter  EmptyResponseKind = "content_filter"
	EmptyResponseReasoningOnly  EmptyResponseKind = "reasoning_only"
	EmptyResponseToolBlocked    EmptyResponseKind = "tool_blocked"
	EmptyResponseTransientEmpty EmptyResponseKind = "transient_empty"
	EmptyResponseUnknownFinish  EmptyResponseKind = "unknown_finish"
)

// EmptyResponseClassification 是分类结果；Kind 为 "not_empty" 表示无需处理。
type EmptyResponseClassification struct {
	Kind      string
	Retryable bool
}

// EmptyResponseRecoveryState 是本轮已用的空回复重试次数。
type EmptyResponseRecoveryState struct {
	Retries int
}

// CreateEmptyResponseRecoveryState 创建零计数状态。
func CreateEmptyResponseRecoveryState() EmptyResponseRecoveryState {
	return EmptyResponseRecoveryState{Retries: 0}
}

// MaxEmptyResponseRetries 是一轮内可重问的次数上限。
const MaxEmptyResponseRetries = 2

var contentFilterFinishReasons = map[string]bool{
	"content_filter": true, "content-filter": true, "content_filtered": true,
	"refusal": true, "safety": true, "recitation": true, "blocked": true,
}

var toolFinishReasons = map[string]bool{
	"tool_calls": true, "tool-calls": true, "function_call": true, "function_calls": true,
}

var cleanFinishReasons = map[string]bool{
	"stop": true, "end_turn": true, "end-turn": true, "stop_sequence": true,
	"complete": true, "completed": true, "finished": true,
}

func normalizeFinishReason(finishReason *string) string {
	if finishReason == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(*finishReason))
}

// ClassifyEmptyResponse 分类一个没有可见输出的轮次；长度截断留给截断恢复层，这里算 not_empty。
func ClassifyEmptyResponse(content string, reasoning string, toolCallCount int, finishReason *string) EmptyResponseClassification {
	if strings.TrimSpace(content) != "" || toolCallCount > 0 {
		return EmptyResponseClassification{Kind: "not_empty"}
	}
	normalized := normalizeFinishReason(finishReason)
	if IsLengthFinishReason(&normalized) {
		return EmptyResponseClassification{Kind: "not_empty"}
	}
	if contentFilterFinishReasons[normalized] {
		return EmptyResponseClassification{Kind: string(EmptyResponseContentFilter), Retryable: false}
	}
	if toolFinishReasons[normalized] {
		return EmptyResponseClassification{Kind: string(EmptyResponseToolBlocked), Retryable: true}
	}
	if strings.TrimSpace(reasoning) != "" {
		return EmptyResponseClassification{Kind: string(EmptyResponseReasoningOnly), Retryable: true}
	}
	if normalized == "" || cleanFinishReasons[normalized] {
		return EmptyResponseClassification{Kind: string(EmptyResponseTransientEmpty), Retryable: true}
	}
	return EmptyResponseClassification{Kind: string(EmptyResponseUnknownFinish), Retryable: false}
}

// EmptyResponseNudge 返回需要模型改变做法的可重试类型的轻推文本。
func EmptyResponseNudge(kind EmptyResponseKind) *string {
	switch kind {
	case EmptyResponseReasoningOnly:
		text := ReasoningOnlyNudge
		return &text
	case EmptyResponseToolBlocked:
		text := ToolBlockedNudge
		return &text
	}
	return nil
}

// ReasoningOnlyNudge 是只有推理没有答案时的轻推。
const ReasoningOnlyNudge = "[System notice] Your previous reply contained only reasoning and no answer " +
	"or tool call. Write the answer or emit the tool call now, using the " +
	"reasoning you already produced."

// ToolBlockedNudge 是工具调用未送达时的轻推。
const ToolBlockedNudge = "[System notice] Your previous reply signalled a tool call but no complete " +
	"tool call arrived; it may have been malformed or blocked. Re-emit the " +
	"complete tool call with valid JSON arguments."

// EmptyResponseRetryNotice 返回重试时展示的一行提示。
func EmptyResponseRetryNotice(kind EmptyResponseKind, attempt int, maxAttempts int) string {
	reason := "the model returned an empty reply"
	switch kind {
	case EmptyResponseReasoningOnly:
		reason = "the model returned only reasoning"
	case EmptyResponseToolBlocked:
		reason = "the model announced a tool call that never arrived"
	}
	return fmt.Sprintf("Retrying (%d/%d): %s.", attempt, maxAttempts, reason)
}

// EmptyResponseTerminalNotice 返回不可恢复类型对用户的终结说明。
func EmptyResponseTerminalNotice(kind EmptyResponseKind) string {
	switch kind {
	case EmptyResponseContentFilter:
		return "The model returned no content because the response was blocked by a " +
			"content filter. Retrying is unlikely to help - try rephrasing the " +
			"request."
	case EmptyResponseReasoningOnly:
		return "The model returned only reasoning and no answer after retries. Try " +
			"again, raise the output token limit, or switch to a model that " +
			"finishes its replies."
	case EmptyResponseToolBlocked:
		return "The model announced a tool call but no complete call arrived after " +
			"retries. Try again or simplify the requested tool arguments."
	case EmptyResponseTransientEmpty:
		return "The model returned an empty reply after retries. The provider may be " +
			"having a transient problem - try again shortly."
	case EmptyResponseUnknownFinish:
		return "The model ended without a recognized finish reason and produced no " +
			"output. Check the provider's response or switch models."
	}
	return ""
}
