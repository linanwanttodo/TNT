// 文件用途：子代理裁决接入宿主证据账本的测试。
package subagent

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/evidence"
)

func toolState(id, name string, args map[string]any, output string, status string) core.ToolCallState {
	return core.ToolCallState{
		ToolCallID: id,
		ToolCall: core.ToolCall{
			ID:       id,
			Type:     "function",
			Function: core.ToolCallFunction{Name: name},
		},
		Status:     status,
		ParsedArgs: args,
		Output:     []core.ContextItem{{Content: output}},
	}
}

func TestAdjudicateVerdictAcceptsReviewPassWithoutWork(t *testing.T) {
	ledger := evidence.NewLedger()
	out, ok := AdjudicateVerdict("findings\nVERDICT: PASS\n", ledger)
	if !ok || out.Verdict != VerdictPass {
		t.Fatalf("只读评审的 PASS 应被接受: %+v ok=%v", out, ok)
	}
	if out.Overridden || out.FalseCompletion || ledger.FalseCompletions() != 0 {
		t.Fatalf("不应记虚假完成: %+v", out)
	}
}

func TestAdjudicateVerdictRefusesPassBackedByFailedCheck(t *testing.T) {
	ledger := evidence.NewLedger()
	ledger.Record(evidence.Receipt{ToolName: "Edit", Success: true, Mutation: true, Write: true})
	ledger.Record(evidence.Receipt{ToolName: "Bash", Success: false, Command: "go test ./...", Verification: evidence.VerificationFailed})

	out, ok := AdjudicateVerdict("VERDICT: PASS", ledger)
	if !ok || out.Verdict != VerdictFail {
		t.Fatalf("检查失败时 PASS 应降级为 fail: %+v ok=%v", out, ok)
	}
	if !out.Overridden || !out.FalseCompletion {
		t.Fatalf("模型声明应被宿主拒绝: %+v", out)
	}
	if ledger.FalseCompletions() != 1 {
		t.Fatalf("false_completions = %d, want 1", ledger.FalseCompletions())
	}
}

func TestAdjudicateVerdictDowngradesPassWithUnverifiedChange(t *testing.T) {
	ledger := evidence.NewLedger()
	ledger.Record(evidence.Receipt{ToolName: "Edit", Success: true, Mutation: true, Write: true})
	out, ok := AdjudicateVerdict("VERDICT: PASS", ledger)
	if !ok || out.Verdict != VerdictPartial || !out.FalseCompletion {
		t.Fatalf("改过文件却无验证回执应降级为 partial: %+v ok=%v", out, ok)
	}
}

func TestAdjudicateVerdictWithoutLine(t *testing.T) {
	if _, ok := AdjudicateVerdict("no verdict here", evidence.NewLedger()); ok {
		t.Fatal("没有独立成行的裁决时 ok 应为 false")
	}
}

func TestLedgerFromHistoryRebuildsReceipts(t *testing.T) {
	history := []core.ChatHistoryItem{{ToolCallStates: []core.ToolCallState{
		toolState("1", "Edit", map[string]any{"file_path": "/tmp/a.go"}, "ok", "done"),
		toolState("2", "Bash", map[string]any{"command": "go test ./..."}, "Exit code 1\nFAIL", "errored"),
		toolState("3", "Bash", map[string]any{"command": "go vet ./..."}, "", "done"),
	}}}
	ledger := LedgerFromHistory(history)
	if ledger.Len() != 3 {
		t.Fatalf("len = %d, want 3", ledger.Len())
	}
	if !ledger.HasMutations() {
		t.Fatal("编辑应记为改动回执")
	}
	receipts := ledger.Receipts()
	if receipts[1].Command != "go test ./..." || receipts[1].Verification != evidence.VerificationFailed {
		t.Fatalf("失败命令应有失败回执: %+v", receipts[1])
	}
	if receipts[2].Verification != evidence.VerificationPassed {
		t.Fatalf("通过命令应有通过回执: %+v", receipts[2])
	}

	out, ok := AdjudicateVerdict("done\nVERDICT: PASS\n", ledger)
	if !ok || out.Verdict != VerdictFail || !out.FalseCompletion {
		t.Fatalf("测试失败的子代理不应拿到 pass: %+v ok=%v", out, ok)
	}
}
