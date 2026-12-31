// 文件用途：宿主证据账本与完成裁决测试。
package evidence

import (
	"strings"
	"testing"
)

func TestLedgerRecordAndQuery(t *testing.T) {
	ledger := NewLedger()
	if ledger.Len() != 0 || ledger.HasMutations() {
		t.Fatalf("新账本应为空: len=%d hasMutations=%v", ledger.Len(), ledger.HasMutations())
	}
	ledger.Record(Receipt{ToolName: "Bash", Success: true, Command: "  go test ./...  "})
	ledger.Record(Receipt{ToolName: "Edit", Success: true, Mutation: true, Write: true, Paths: []string{"a.go"}})
	if ledger.Len() != 2 {
		t.Fatalf("len = %d, want 2", ledger.Len())
	}
	receipts := ledger.Receipts()
	if receipts[0].Command != "go test ./..." {
		t.Fatalf("命令应折叠空白: %q", receipts[0].Command)
	}
	if !ledger.HasMutations() {
		t.Fatal("改过文件的账本应有改动回执")
	}
	ledger.Reset()
	if ledger.Len() != 0 || ledger.HasMutations() {
		t.Fatal("Reset 后账本应为空")
	}
}

func TestEvaluateRefusesClaimOverFailedCheck(t *testing.T) {
	ledger := NewLedger()
	ledger.Record(Receipt{ToolName: "Edit", Success: true, Mutation: true, Write: true})
	ledger.Record(Receipt{ToolName: "Bash", Success: false, Command: "go test ./...", Verification: VerificationFailed})

	result := ledger.Adjudicate(Claim{Completed: true, Verified: []string{"go test ./..."}})
	if result.Verdict != VerdictFailed {
		t.Fatalf("verdict = %q, want %q", result.Verdict, VerdictFailed)
	}
	if !result.Overridden || !result.FalseCompletion {
		t.Fatalf("模型声明应被宿主拒绝: %+v", result)
	}
	if ledger.FalseCompletions() != 1 {
		t.Fatalf("false_completions = %d, want 1", ledger.FalseCompletions())
	}
	var kinds []string
	for _, gap := range result.Gaps {
		kinds = append(kinds, gap.Kind)
	}
	joined := strings.Join(kinds, ",")
	if !strings.Contains(joined, GapFailedVerification) || !strings.Contains(joined, GapUnbackedClaim) {
		t.Fatalf("gaps = %v，应同时有失败验证与未兑现声明", kinds)
	}
}

func TestEvaluateAcceptsBackedClaimAndCountsNothing(t *testing.T) {
	ledger := NewLedger()
	ledger.Record(Receipt{ToolName: "Edit", Success: true, Mutation: true, Write: true})
	ledger.Record(Receipt{ToolName: "Bash", Success: true, Command: "go test ./...", Verification: VerificationPassed})

	result := ledger.Adjudicate(Claim{Completed: true, Verified: []string{"go test ./..."}})
	if result.Verdict != VerdictCompleted {
		t.Fatalf("verdict = %q, want %q (gaps=%v)", result.Verdict, VerdictCompleted, result.Gaps)
	}
	if result.Overridden || result.FalseCompletion {
		t.Fatalf("宿主已背书的声明不应被拒绝: %+v", result)
	}
	if ledger.FalseCompletions() != 0 {
		t.Fatalf("false_completions = %d, want 0", ledger.FalseCompletions())
	}
}

func TestEvaluateRefusesClaimRunBeforeLatestMutation(t *testing.T) {
	ledger := NewLedger()
	ledger.Record(Receipt{ToolName: "Bash", Success: true, Command: "go test ./...", Verification: VerificationPassed})
	ledger.Record(Receipt{ToolName: "Edit", Success: true, Mutation: true, Write: true})

	result := ledger.Adjudicate(Claim{Completed: true, Verified: []string{"go test ./..."}})
	if result.Verdict != VerdictIncomplete {
		t.Fatalf("verdict = %q, want %q", result.Verdict, VerdictIncomplete)
	}
	if !result.FalseCompletion || ledger.FalseCompletions() != 1 {
		t.Fatalf("改动后未重跑检查应记虚假完成: %+v count=%d", result, ledger.FalseCompletions())
	}
}

func TestEvaluateRefusesClaimWithNoReceipt(t *testing.T) {
	ledger := NewLedger()
	ledger.Record(Receipt{ToolName: "Edit", Success: true, Mutation: true, Write: true})
	result := ledger.Adjudicate(Claim{Completed: true, Verified: []string{"go vet ./..."}})
	if result.Verdict != VerdictIncomplete || !result.FalseCompletion {
		t.Fatalf("没有运行回执的声明应被拒绝: %+v", result)
	}
	found := false
	for _, gap := range result.Gaps {
		if gap.Kind == GapUnbackedClaim && strings.Contains(gap.Detail, "没有运行回执") {
			found = true
		}
	}
	if !found {
		t.Fatalf("gaps = %+v，应指出缺少运行回执", result.Gaps)
	}
}

func TestEvaluateNoWorkIsNoVerdict(t *testing.T) {
	ledger := NewLedger()
	result := ledger.Adjudicate(Claim{})
	if result.Verdict != VerdictNone || result.FalseCompletion {
		t.Fatalf("空账本无声明应为 none: %+v", result)
	}
	if ledger.FalseCompletions() != 0 {
		t.Fatalf("false_completions = %d, want 0", ledger.FalseCompletions())
	}
}

func TestEvaluateUnclassifiedPendingIsNotFailure(t *testing.T) {
	ledger := NewLedger()
	ledger.Record(Receipt{ToolName: "Edit", Success: true, Mutation: true, Write: true})
	ledger.Record(Receipt{ToolName: "Bash", Success: false, Command: "go test ./...", Verification: VerificationNotRun})
	ledger.Record(Receipt{ToolName: "Bash", Success: true, Command: "go test ./...", Verification: VerificationPassed})
	result := Evaluate(ledger, Claim{Completed: true})
	if result.Verdict != VerdictCompleted {
		t.Fatalf("未运行的回执不应否定后来的通过结果: %+v", result)
	}
}

func TestCommandMatchesIgnoresWhitespace(t *testing.T) {
	if !CommandMatches("go  test   ./...", " go test ./... ") {
		t.Fatal("空白差异不应改变命令身份")
	}
	if CommandMatches("go test ./...", "go vet ./...") {
		t.Fatal("不同命令不应匹配")
	}
}
