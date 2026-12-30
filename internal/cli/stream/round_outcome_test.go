// 单轮流式结果分类测试：中断优先、溢出恢复、提前结束、重复检测与继续。
//
// 来源：extensions/cli/src/stream/roundOutcome.test.ts
package stream_test

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/loop"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func classifyRound(overrides stream.RoundOutcomeInput) stream.RoundOutcome {
	overrides.MaxOverflowRecoveries = 3
	return stream.ClassifyRoundOutcome(overrides)
}

func TestClassifyRoundOutcomeReportsInterruptBeforeFault(t *testing.T) {
	stop := loop.TerminalStopContextOverflow
	detection := &loop.LoopDetection{
		Kind:        loop.LoopKindSingleMessageSingleLine,
		Pattern:     "same line",
		Repetitions: 6,
		Fingerprint: "fingerprint",
	}
	got := classifyRound(stream.RoundOutcomeInput{
		Aborted:       true,
		AbortReason:   loop.RequestTimeoutAbort,
		TerminalStop:  &stop,
		LoopDetection: detection,
	})
	if got.Kind != stream.RoundOutcomeAbort || got.Reason != loop.TerminationRequestTimeout {
		t.Fatalf("outcome = %#v", got)
	}
	got = classifyRound(stream.RoundOutcomeInput{Aborted: true, TerminalStop: &stop})
	if got.Kind != stream.RoundOutcomeAbort || got.Reason != loop.TerminationUserAbort {
		t.Fatalf("outcome = %#v", got)
	}
}

func TestClassifyRoundOutcomeRecoversOverflowWhileAttemptsRemain(t *testing.T) {
	stop := loop.TerminalStopContextOverflow
	got := classifyRound(stream.RoundOutcomeInput{TerminalStop: &stop})
	if got.Kind != stream.RoundOutcomeOverflow || got.Exhausted {
		t.Fatalf("outcome = %#v", got)
	}
}

func TestClassifyRoundOutcomeGivesUpOnOverflowWhenAttemptsSpent(t *testing.T) {
	stop := loop.TerminalStopContextOverflow
	got := classifyRound(stream.RoundOutcomeInput{TerminalStop: &stop, OverflowRecoveries: 3})
	if got.Kind != stream.RoundOutcomeOverflow || !got.Exhausted {
		t.Fatalf("outcome = %#v", got)
	}
}

func TestClassifyRoundOutcomeTreatsOtherEarlyEndAsRetryableTerminal(t *testing.T) {
	stop := loop.TerminalStopStreamStall
	got := classifyRound(stream.RoundOutcomeInput{TerminalStop: &stop})
	if got.Kind != stream.RoundOutcomeTerminal || got.Stop != loop.TerminalStopStreamStall {
		t.Fatalf("outcome = %#v", got)
	}
}

func TestClassifyRoundOutcomeChecksRepetitionAfterAbortAndTerminalStop(t *testing.T) {
	detection := &loop.LoopDetection{
		Kind:        loop.LoopKindSingleMessageSingleLine,
		Pattern:     "same line",
		Repetitions: 6,
		Fingerprint: "fingerprint",
	}
	got := classifyRound(stream.RoundOutcomeInput{LoopDetection: detection})
	if got.Kind != stream.RoundOutcomeLoop || got.Detection != detection {
		t.Fatalf("outcome = %#v", got)
	}
	stop := loop.TerminalStopStreamStall
	got = classifyRound(stream.RoundOutcomeInput{TerminalStop: &stop, LoopDetection: detection})
	if got.Kind != stream.RoundOutcomeTerminal || got.Stop != loop.TerminalStopStreamStall {
		t.Fatalf("outcome = %#v", got)
	}
}

func TestClassifyRoundOutcomeContinuesWithNoFault(t *testing.T) {
	got := classifyRound(stream.RoundOutcomeInput{})
	if got.Kind != stream.RoundOutcomeContinue {
		t.Fatalf("outcome = %#v", got)
	}
}
