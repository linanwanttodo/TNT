// 一轮流式结果对回合的含义：中断优先于任何故障，长度拒绝取决于剩余恢复次数，
// 提前结束有预算才重试，输出重复放在最后解释（卡流可能看起来像重复）。
//
// 来源：core/stream/roundOutcome.ts
package stream

import (
	"github.com/linanwanttodo/TNT/internal/core/loop"
)

// RoundOutcomeKind 是轮次结论种类。
type RoundOutcomeKind string

const (
	RoundOutcomeAbort    RoundOutcomeKind = "abort"
	RoundOutcomeOverflow RoundOutcomeKind = "overflow"
	RoundOutcomeTerminal RoundOutcomeKind = "terminal"
	RoundOutcomeLoop     RoundOutcomeKind = "loop"
	RoundOutcomeContinue RoundOutcomeKind = "continue"
)

// RoundOutcome 是一轮流式结果的结论。
type RoundOutcome struct {
	Kind RoundOutcomeKind
	// Reason 是 abort 时的终止原因。
	Reason loop.TerminationReason
	// Exhausted 是 overflow 时恢复预算是否耗尽。
	Exhausted bool
	// Stop 是 terminal 时的结束分类。
	Stop loop.TerminalStopKind
	// Detection 是 loop 时的重复检测结果。
	Detection *loop.LoopDetection
}

// RoundOutcomeInput 是分类入参。
type RoundOutcomeInput struct {
	Aborted               bool
	AbortReason           any
	TerminalStop          *loop.TerminalStopKind
	LoopDetection         *loop.LoopDetection
	OverflowRecoveries    int
	MaxOverflowRecoveries int
}

// ClassifyRoundOutcome 按策略顺序给出一轮流式结果的结论。
func ClassifyRoundOutcome(input RoundOutcomeInput) RoundOutcome {
	if input.Aborted {
		reason := loop.TerminationUserAbort
		if input.AbortReason == loop.RequestTimeoutAbort {
			reason = loop.TerminationRequestTimeout
		}
		return RoundOutcome{Kind: RoundOutcomeAbort, Reason: reason}
	}
	if input.TerminalStop != nil && *input.TerminalStop == loop.TerminalStopContextOverflow {
		return RoundOutcome{
			Kind:      RoundOutcomeOverflow,
			Exhausted: input.OverflowRecoveries >= input.MaxOverflowRecoveries,
		}
	}
	if input.TerminalStop != nil {
		return RoundOutcome{Kind: RoundOutcomeTerminal, Stop: *input.TerminalStop}
	}
	// 重复检查在 abort 判断之后，被中断的流永远不会被报告为模型循环。
	if input.LoopDetection != nil {
		return RoundOutcome{Kind: RoundOutcomeLoop, Detection: input.LoopDetection}
	}
	return RoundOutcome{Kind: RoundOutcomeContinue}
}
