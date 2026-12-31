package subagent

import (
	"strings"
	"testing"

	subagentruntime "github.com/linanwanttodo/TNT/internal/core/subagent/runtime"
)

func setupResultReferenceTest(t *testing.T) {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	subagentruntime.ResetSubagentLedgerForTests()
	t.Cleanup(subagentruntime.ResetSubagentLedgerForTests)
}

func upsertLedgerTestRun(runID string, status subagentruntime.SubagentRunStatus, response string) {
	subagentruntime.UpsertSubagentLedgerEntry(subagentruntime.SubagentRunLedgerEntry{
		RunID:           runID,
		SessionID:       "child-" + runID,
		ParentSessionID: "parent",
		RealmID:         1,
		AgentType:       "explore",
		CreatedAt:       1000,
		UpdatedAt:       2000,
		Status:          status,
		PendingMessages: []string{},
		Result:          &subagentruntime.SubagentRunResult{Success: status == subagentruntime.RunStatusDone, Response: response},
	})
}

func TestListAndReadSubagentResultPaging(t *testing.T) {
	setupResultReferenceTest(t)
	upsertLedgerTestRun("run-1", subagentruntime.RunStatusDone, "你好世界abc")
	upsertLedgerTestRun("run-2", subagentruntime.RunStatusRunning, "")

	all := ListSubagentResults("", "")
	if len(all) != 2 {
		t.Fatalf("records = %#v", all)
	}
	done := ListSubagentResults("parent", "done")
	if len(done) != 1 || done[0].Ref != "run-1" || done[0].Bytes != len("你好世界abc") {
		t.Fatalf("done records = %#v", done)
	}

	page, record, err := ReadSubagentResult("run-1", 0, 6)
	if err != nil {
		t.Fatalf("ReadSubagentResult: %v", err)
	}
	if record.Ref != "run-1" || !strings.Contains(page, "你好") || !strings.Contains(page, "More remains") {
		t.Fatalf("page = %q record = %#v", page, record)
	}
	// run-2 没有可读结果，但读取空内容应返回头部与结束标记。
	empty, _, err := ReadSubagentResult("run-2", 0, 0)
	if err != nil || !strings.Contains(empty, "End of subagent result") {
		t.Fatalf("empty page = %q err = %v", empty, err)
	}
	if _, _, err := ReadSubagentResult("run-1", 1, 6); err == nil {
		t.Fatal("offset in the middle of a rune must fail")
	}
	if _, _, err := ReadSubagentResult("missing", 0, 0); err == nil {
		t.Fatal("unknown ref must fail")
	}
	if _, _, err := ReadSubagentResult("run-1", 0, SubagentResultMaxBytes+1); err == nil {
		t.Fatal("oversized limit must fail")
	}
}

func TestCancelSubagentRunUpdatesLedger(t *testing.T) {
	setupResultReferenceTest(t)
	upsertLedgerTestRun("run-1", subagentruntime.RunStatusRunning, "")
	upsertLedgerTestRun("run-2", subagentruntime.RunStatusDone, "ok")

	changed, err := CancelSubagentRun("run-1")
	if err != nil || !changed {
		t.Fatalf("cancel run-1 changed=%v err=%v", changed, err)
	}
	records := ListSubagentResults("", "cancelled")
	if len(records) != 1 || records[0].Ref != "run-1" {
		t.Fatalf("records = %#v", records)
	}
	changed, err = CancelSubagentRun("run-1")
	if err != nil || changed {
		t.Fatalf("second cancel changed=%v err=%v", changed, err)
	}
	changed, err = CancelSubagentRun("run-2")
	if err != nil || changed {
		t.Fatalf("settled cancel changed=%v err=%v", changed, err)
	}
	if _, err := CancelSubagentRun("missing"); err == nil {
		t.Fatal("unknown ref must fail")
	}
}
