// 文件用途：子代理运行账本测试（1:1 翻译自 runtime/ledger.test.ts）：落盘、
// 进程退出后落定未结算运行、更新已结束运行不再落定、按父会话过滤与裁剪。
//
// 来源：extensions/cli/src/subagent/runtime/ledger.test.ts
package runtime

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	coreruntime "github.com/linanwanttodo/TNT/internal/core/subagent/runtime"
)

func setupLedgerTest(t *testing.T) {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	coreruntime.ResetSubagentLedgerForTests()
	t.Cleanup(coreruntime.ResetSubagentLedgerForTests)
}

func ledgerTestEntry(runID string, status coreruntime.SubagentRunStatus) coreruntime.SubagentRunLedgerEntry {
	now := time.Now().UnixMilli()
	return coreruntime.SubagentRunLedgerEntry{
		RunID:           runID,
		SessionID:       "child-" + runID,
		ParentSessionID: "parent",
		RealmID:         1,
		AgentType:       "agent",
		CreatedAt:       now,
		UpdatedAt:       now,
		Status:          status,
		PendingMessages: []string{},
	}
}

func TestSubagentRunLedgerPersistsAndSettlesWhenProcessGone(t *testing.T) {
	setupLedgerTest(t)
	coreruntime.UpsertSubagentLedgerEntry(ledgerTestEntry("run-1", coreruntime.RunStatusRunning))
	if _, err := os.Stat(coreruntime.SubagentLedgerPath()); err != nil {
		t.Fatalf("ledger file missing: %v", err)
	}
	coreruntime.ResetSubagentLedgerForTests()
	entries := coreruntime.ListSubagentLedger("parent")
	if len(entries) == 0 {
		t.Fatal("no entries")
	}
	settled := entries[0]
	if settled.RunID != "run-1" || settled.Status != coreruntime.RunStatusFailed {
		t.Fatalf("settled = %#v", settled)
	}
	if settled.Result == nil || settled.Result.Success {
		t.Fatalf("result = %#v", settled.Result)
	}
	if !strings.Contains(settled.Result.Error, "process exited") {
		t.Fatalf("error = %s", settled.Result.Error)
	}
}

func TestSubagentRunLedgerUpdatesFinishedRunWithoutSettlingAgain(t *testing.T) {
	setupLedgerTest(t)
	coreruntime.UpsertSubagentLedgerEntry(ledgerTestEntry("run-2", coreruntime.RunStatusRunning))
	done := coreruntime.RunStatusDone
	coreruntime.UpdateSubagentLedgerEntry("run-2", coreruntime.SubagentLedgerUpdate{
		Status: &done,
		Result: &coreruntime.SubagentRunResult{Success: true, Response: "finished"},
	})
	coreruntime.ResetSubagentLedgerForTests()
	entries := coreruntime.ListSubagentLedger("parent")
	if len(entries) == 0 {
		t.Fatal("no entries")
	}
	first := entries[0]
	if first.RunID != "run-2" || first.Status != coreruntime.RunStatusDone {
		t.Fatalf("entry = %#v", first)
	}
	if first.Result == nil || !first.Result.Success || first.Result.Response != "finished" {
		t.Fatalf("result = %#v", first.Result)
	}
}

func TestSubagentRunLedgerFiltersByParentAndKeepsNewest(t *testing.T) {
	setupLedgerTest(t)
	base := time.Now().UnixMilli()
	for index := 0; index < 5; index++ {
		item := ledgerTestEntry("run-"+strconv.Itoa(index), coreruntime.RunStatusDone)
		item.UpdatedAt = base + int64(index)
		coreruntime.UpsertSubagentLedgerEntry(item)
	}
	if got := len(coreruntime.ListSubagentLedger("parent")); got != 5 {
		t.Fatalf("parent entries = %d", got)
	}
	if got := len(coreruntime.ListSubagentLedger("other")); got != 0 {
		t.Fatalf("other entries = %d", got)
	}
	coreruntime.PruneSubagentLedger(2)
	kept := coreruntime.ListSubagentLedger("")
	if len(kept) != 2 {
		t.Fatalf("kept = %d", len(kept))
	}
	if kept[0].RunID != "run-4" || kept[1].RunID != "run-3" {
		t.Fatalf("kept = %#v", kept)
	}
}
