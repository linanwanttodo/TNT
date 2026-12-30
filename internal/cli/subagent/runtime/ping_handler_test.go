// 文件用途：父输入请求测试（1:1 翻译自 runtime/pingHandler.test.ts）：子运行
// 暂停为 waiting_input、中止当前执行，并广播带子会话与问题的 subagent.ping 事件。
//
// 来源：extensions/cli/src/subagent/runtime/pingHandler.test.ts
package runtime

import (
	"testing"

	coreruntime "github.com/linanwanttodo/TNT/internal/core/subagent/runtime"
)

func TestRequestParentInputPausesChildAndPublishesPing(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	coreruntime.ClearSubagentRuns()
	previousPublish := coreruntime.PublishAgentEventHook
	t.Cleanup(func() {
		coreruntime.ClearSubagentRuns()
		coreruntime.PublishAgentEventHook = previousPublish
		coreruntime.ResetSubagentLedgerForTests()
	})
	events := []map[string]any{}
	coreruntime.PublishAgentEventHook = func(event map[string]any) {
		events = append(events, event)
	}
	run := coreruntime.CreateSubagentRun(coreruntime.CreateSubagentRunInput{
		SessionID:       "child-1",
		ParentSessionID: "parent-1",
		RealmID:         1,
		Agent:           coreruntime.ModelServiceState{Model: &coreruntime.ModelConfigState{Name: "explore"}},
	})
	if err := coreruntime.RequestParentInput(run, "Which migration should I keep?"); err != nil {
		t.Fatal(err)
	}
	if run.Status != coreruntime.RunStatusWaitingInput {
		t.Fatalf("status = %s", run.Status)
	}
	if !run.AbortController.Aborted() {
		t.Fatal("abort controller not aborted")
	}
	if len(events) != 1 {
		t.Fatalf("events = %d", len(events))
	}
	event := events[0]
	if event["type"] != "subagent.ping" || event["sessionId"] != "parent-1" || event["childSessionId"] != "child-1" || event["content"] != "Which migration should I keep?" {
		t.Fatalf("event = %#v", event)
	}
}
