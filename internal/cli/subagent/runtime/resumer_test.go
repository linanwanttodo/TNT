// 文件用途：子代理消息队列测试（1:1 翻译自 runtime/resumer.test.ts）：
// 转向消息保持顺序，并且只被取走一次。
//
// 来源：extensions/cli/src/subagent/runtime/resumer.test.ts
package runtime

import (
	"reflect"
	"testing"

	coreruntime "github.com/linanwanttodo/TNT/internal/core/subagent/runtime"
)

func TestSubagentMessageQueueKeepsSteersOrderedAndDrainsOnce(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	coreruntime.ClearSubagentRuns()
	t.Cleanup(func() {
		coreruntime.ClearSubagentRuns()
		coreruntime.ResetSubagentLedgerForTests()
	})
	run := coreruntime.CreateSubagentRun(coreruntime.CreateSubagentRunInput{
		SessionID:       "child-1",
		ParentSessionID: "parent-1",
		RealmID:         1,
		Agent:           coreruntime.ModelServiceState{Model: &coreruntime.ModelConfigState{Name: "explore"}},
	})
	QueueSubagentMessage(run, "first")
	QueueSubagentMessage(run, "second")
	QueueSubagentMessage(run, "  ")

	if got := TakePendingMessages(run); !reflect.DeepEqual(got, []string{"first", "second"}) {
		t.Fatalf("pending = %v", got)
	}
	if got := TakePendingMessages(run); len(got) != 0 {
		t.Fatalf("second drain = %v", got)
	}
}
