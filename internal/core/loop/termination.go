// 对话轮次的终止原因：把"为什么停"显式命名，UI/headless/审查线程才能如实
// 标注被截断的轮次，而不是把半截答案当成完成。
//
// 来源：core/loop/termination.ts
package loop

import (
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// TerminationReason 是轮次终止原因。
type TerminationReason string

const (
	// TerminationNoToolCalls 模型回复且没有请求工具，正常结束。
	TerminationNoToolCalls TerminationReason = "no_tool_calls"
	// TerminationUserAbort 用户中止或 abort signal 触发。
	TerminationUserAbort TerminationReason = "user_abort"
	// TerminationMaxSteps 达到轮数上限。
	TerminationMaxSteps TerminationReason = "max_steps"
	// TerminationCompactionCircuitOpen 自动压缩连续失败次数过多。
	TerminationCompactionCircuitOpen TerminationReason = "compaction_circuit_open"
	// TerminationStreamStall 流反复提前结束且重试无济于事。
	TerminationStreamStall TerminationReason = "stream_stall"
	// TerminationContextUnrecoverable 上下文窗口无法通过压缩恢复。
	TerminationContextUnrecoverable TerminationReason = "context_unrecoverable"
	// TerminationLoopDetected 输出自我重复疑似循环。
	TerminationLoopDetected TerminationReason = "loop_detected"
	// TerminationHookStop 调用方 hook 要求结束。
	TerminationHookStop TerminationReason = "hook_stop"
	// TerminationToolStop 工具要求不再继续。
	TerminationToolStop TerminationReason = "tool_stop"
	// TerminationRequestTimeout 调用方的墙钟时限到期。
	TerminationRequestTimeout TerminationReason = "request_timeout"
	// TerminationVerificationFailed 轮次改了文件但声明校验未通过。
	TerminationVerificationFailed TerminationReason = "verification_failed"
	// TerminationEmptyResponse 限定重试后模型仍没有返回内容或只有推理。
	TerminationEmptyResponse TerminationReason = "empty_response"
	// TerminationContentFiltered provider 以内容过滤拦截了回复。
	TerminationContentFiltered TerminationReason = "content_filtered"
)

// RequestTimeoutAbortMarker 是种标记值，让循环区分超时中止与用户按 Ctrl+C。
// JS 用 Symbol；Go 用独立哨兵类型避免与普通值相撞。
type requestTimeoutAbortType struct{}

func (requestTimeoutAbortType) Error() string { return "request timeout" }

// RequestTimeoutAbort 是请求超时中止的哨兵值（error 以便 context.WithCancelCause 使用）。
var RequestTimeoutAbort error = requestTimeoutAbortType{}

// normalEndings 是非截断的终止状态。
var normalEndings = map[TerminationReason]bool{
	TerminationNoToolCalls: true,
	TerminationUserAbort:   true,
	TerminationHookStop:    true,
	TerminationToolStop:    true,
}

// IsNormalTermination 判断轮次是否有意完成：截断的轮次仍有可用输出，但调用方应提示被截断。
func IsNormalTermination(reason TerminationReason) bool {
	return normalEndings[reason]
}

// ExitCodeForTermination 返回进程退出码：截断都是失败（1），正常结束（含用户中止）是 0。
func ExitCodeForTermination(reason *TerminationReason) int {
	if reason == nil || IsNormalTermination(*reason) {
		return 0
	}
	return 1
}

// TerminationDetail 是描述终止时的可选细节。
type TerminationDetail struct {
	MaxSteps *int
}

// DescribeTermination 返回面向用户的一行说明；正常结束返回 nil。
func DescribeTermination(reason TerminationReason, detail *TerminationDetail) *string {
	text := ""
	switch reason {
	case TerminationNoToolCalls, TerminationUserAbort, TerminationHookStop, TerminationToolStop:
		return nil
	case TerminationMaxSteps:
		limit := i18n.T("loop.termination.maxStepsDefault", nil)
		if detail != nil && detail.MaxSteps != nil {
			limit = fmt.Sprintf("%d", *detail.MaxSteps)
		}
		text = i18n.T("loop.termination.maxSteps", map[string]any{"limit": limit})
	case TerminationCompactionCircuitOpen:
		text = i18n.T("loop.termination.compactionCircuit", nil)
	case TerminationStreamStall:
		text = i18n.T("loop.termination.streamStall", nil)
	case TerminationContextUnrecoverable:
		text = i18n.T("loop.termination.contextUnrecoverable", nil)
	case TerminationLoopDetected:
		text = i18n.T("loop.termination.loopDetected", nil)
	case TerminationRequestTimeout:
		text = i18n.T("loop.termination.requestTimeout", nil)
	case TerminationVerificationFailed:
		text = i18n.T("loop.termination.verificationFailed", nil)
	case TerminationEmptyResponse:
		text = i18n.T("loop.termination.emptyResponse", nil)
	case TerminationContentFiltered:
		text = i18n.T("loop.termination.contentFiltered", nil)
	default:
		return nil
	}
	return &text
}
