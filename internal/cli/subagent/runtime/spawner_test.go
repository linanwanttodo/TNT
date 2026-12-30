// 文件用途：子代理运行登记表测试（1:1 翻译自 runtime/spawner.test.ts）：唯一
// 活句柄、按父列表、状态更新保留身份、已落定运行裁剪，以及裁剪前保留父上下文
// 与排队消息。
//
// 来源：extensions/cli/src/subagent/runtime/spawner.test.ts
package runtime

import (
	"strconv"
	"testing"

	coreruntime "github.com/linanwanttodo/TNT/internal/core/subagent/runtime"
)

func setupSpawnerTest(t *testing.T) {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	coreruntime.ClearSubagentRuns()
	t.Cleanup(func() {
		coreruntime.ClearSubagentRuns()
		coreruntime.ResetSubagentLedgerForTests()
	})
}

func spawnerTestAgent() coreruntime.ModelServiceState {
	return coreruntime.ModelServiceState{Model: &coreruntime.ModelConfigState{Name: "explore"}}
}

func TestSpawnerCreatesUniqueLiveHandleForPersistedChildSession(t *testing.T) {
	setupSpawnerTest(t)
	run := coreruntime.CreateSubagentRun(coreruntime.CreateSubagentRunInput{
		SessionID:       "child-1",
		ParentSessionID: "parent-1",
		RealmID:         7,
		Agent:           spawnerTestAgent(),
	})
	if run.SessionID != "child-1" || run.ParentSessionID != "parent-1" || run.RealmID != 7 || run.AgentType != "explore" || run.Status != coreruntime.RunStatusPending {
		t.Fatalf("run = %#v", run)
	}
	if coreruntime.GetSubagentRun(run.RunID) != run {
		t.Fatal("GetSubagentRun identity mismatch")
	}
	if coreruntime.FindSubagentRunBySessionID("child-1") != run {
		t.Fatal("FindSubagentRunBySessionID identity mismatch")
	}
}

func TestSpawnerListsOnlyRunsForRequestedParent(t *testing.T) {
	setupSpawnerTest(t)
	coreruntime.CreateSubagentRun(coreruntime.CreateSubagentRunInput{
		SessionID: "child-1", ParentSessionID: "parent-1", RealmID: 1, Agent: spawnerTestAgent(),
	})
	coreruntime.CreateSubagentRun(coreruntime.CreateSubagentRunInput{
		SessionID: "child-2", ParentSessionID: "parent-2", RealmID: 1, Agent: spawnerTestAgent(),
	})
	if got := len(coreruntime.ListSubagentRuns("parent-1")); got != 1 {
		t.Fatalf("parent-1 runs = %d", got)
	}
	if got := len(coreruntime.ListSubagentRuns("")); got != 2 {
		t.Fatalf("all runs = %d", got)
	}
}

func TestSpawnerUpdatesStatusWithoutReplacingIdentity(t *testing.T) {
	setupSpawnerTest(t)
	run := coreruntime.CreateSubagentRun(coreruntime.CreateSubagentRunInput{
		SessionID: "child-1", ParentSessionID: "parent-1", RealmID: 1, Agent: spawnerTestAgent(),
	})
	status := coreruntime.RunStatusWaitingInput
	coreruntime.UpdateSubagentRun(run.RunID, coreruntime.SubagentRunUpdate{Status: &status})
	if coreruntime.GetSubagentRun(run.RunID) != run {
		t.Fatal("run identity replaced")
	}
	if run.Status != coreruntime.RunStatusWaitingInput {
		t.Fatalf("status = %s", run.Status)
	}
}

func TestSpawnerDropsOldestSettledRunsPastCap(t *testing.T) {
	setupSpawnerTest(t)
	runs := []*coreruntime.SubagentRun{}
	for index := 0; index <= coreruntime.MaxSettledSubagentRuns; index++ {
		run := coreruntime.CreateSubagentRun(coreruntime.CreateSubagentRunInput{
			SessionID:       "child-" + strconv.Itoa(index),
			ParentSessionID: "parent-1",
			RealmID:         1,
			Agent:           spawnerTestAgent(),
		})
		done := coreruntime.RunStatusDone
		coreruntime.UpdateSubagentRun(run.RunID, coreruntime.SubagentRunUpdate{
			Status: &done,
			Result: &coreruntime.SubagentRunResult{Success: true, Response: "ok"},
		})
		runs = append(runs, run)
	}
	if coreruntime.GetSubagentRun(runs[0].RunID) != nil {
		t.Fatal("oldest settled run still present")
	}
	if coreruntime.GetSubagentRun(runs[len(runs)-1].RunID) == nil {
		t.Fatal("newest settled run missing")
	}
	if got := len(coreruntime.ListSubagentRuns("")); got != coreruntime.MaxSettledSubagentRuns {
		t.Fatalf("runs = %d", got)
	}
}

func TestSpawnerKeepsParentContextAndQueuedMessagesUntilPruned(t *testing.T) {
	setupSpawnerTest(t)
	run := coreruntime.CreateSubagentRun(coreruntime.CreateSubagentRunInput{
		SessionID:       "child-1",
		ParentSessionID: "parent-1",
		RealmID:         1,
		Agent:           spawnerTestAgent(),
		ParentContext:   &coreruntime.AgentRunContext{ID: "ctx-1"},
	})
	run.PendingMessages = append(run.PendingMessages, "steer after settle")
	done := coreruntime.RunStatusDone
	coreruntime.UpdateSubagentRun(run.RunID, coreruntime.SubagentRunUpdate{
		Status: &done,
		Result: &coreruntime.SubagentRunResult{Success: true, Response: "ok"},
	})
	if run.ParentContext == nil || run.ParentContext.ID != "ctx-1" {
		t.Fatalf("parentContext = %#v", run.ParentContext)
	}
	if len(run.PendingMessages) != 1 || run.PendingMessages[0] != "steer after settle" {
		t.Fatalf("pendingMessages = %v", run.PendingMessages)
	}
	if run.Result == nil || run.Result.Response != "ok" {
		t.Fatalf("result = %#v", run.Result)
	}
}
