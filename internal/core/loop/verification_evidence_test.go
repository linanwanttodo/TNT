// 文件用途：验证阶段接入宿主证据账本的完成裁决测试。
package loop

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/evidence"
)

func planTestChecks(state *VerificationState) {
	state.Plan([]ProjectCheck{{
		ID:       "npm:test",
		Kind:     CheckKindTest,
		Command:  "npm run test",
		Script:   &ProjectScript{Name: "test", Body: "vitest run"},
		Required: true,
	}})
}

func TestVerificationStateRefusesUnverifiedCompletion(t *testing.T) {
	state := NewVerificationState()
	planTestChecks(state)
	state.NoteEdit()
	state.Record(CheckResult{CheckID: "npm:test", OK: false})

	result := state.Adjudicate(evidence.Claim{Completed: true, Verified: []string{"npm run test"}})
	if result.Verdict != evidence.VerdictFailed {
		t.Fatalf("verdict = %q, want %q", result.Verdict, evidence.VerdictFailed)
	}
	if !result.Overridden || !result.FalseCompletion {
		t.Fatalf("模型声明应被宿主拒绝: %+v", result)
	}
	if state.FalseCompletions() != 1 {
		t.Fatalf("false_completions = %d, want 1", state.FalseCompletions())
	}
	// 原有投影语义不变：必需检查失败时未满足。
	if state.Satisfied() {
		t.Fatal("失败的必需检查不应满足")
	}
}

func TestVerificationStateAcceptsBackedCompletion(t *testing.T) {
	state := NewVerificationState()
	planTestChecks(state)
	state.NoteEdit()
	state.Record(CheckResult{CheckID: "npm:test", OK: true})

	result := state.Adjudicate(evidence.Claim{Completed: true, Verified: []string{"npm run test"}})
	if result.Verdict != evidence.VerdictCompleted {
		t.Fatalf("verdict = %q, want %q (gaps=%v)", result.Verdict, evidence.VerdictCompleted, result.Gaps)
	}
	if result.FalseCompletion || state.FalseCompletions() != 0 {
		t.Fatalf("通过的检查应背书声明: %+v", result)
	}
	if !state.Satisfied() {
		t.Fatal("所有必需检查通过后应满足")
	}
}

func TestVerificationStateRejectsCompletionAfterEditWithoutCheck(t *testing.T) {
	state := NewVerificationState()
	planTestChecks(state)
	state.Record(CheckResult{CheckID: "npm:test", OK: true})
	// 改动让先前的通过回执作废。
	state.NoteEdit()

	result := state.Adjudicate(evidence.Claim{Completed: true})
	if result.Verdict != evidence.VerdictIncomplete {
		t.Fatalf("verdict = %q, want %q", result.Verdict, evidence.VerdictIncomplete)
	}
	if !result.FalseCompletion || state.FalseCompletions() != 1 {
		t.Fatalf("改动后未重跑检查应记虚假完成: %+v", result)
	}
}

func TestCheckReceiptClassification(t *testing.T) {
	if got := CheckReceipt("npm run test", true, CommandResultPass).Verification; got != evidence.VerificationPassed {
		t.Fatalf("通过检查的分类 = %q", got)
	}
	if got := CheckReceipt("npm run test", false, CommandResultFail).Verification; got != evidence.VerificationFailed {
		t.Fatalf("失败检查的分类 = %q", got)
	}
	pending := CheckReceipt("npm run test", true, CommandResultPending)
	if pending.Verification != evidence.VerificationNotRun || pending.Success {
		t.Fatalf("未报告结果的检查不应算成功: %+v", pending)
	}
}
