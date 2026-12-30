// 文件用途：读取子代理转录测试（1:1 翻译自 runtime/injector.test.ts）：
// 父会话可读自己的子转录，看不到别的父会话或根会话的转录。
//
// 来源：extensions/cli/src/subagent/runtime/injector.test.ts
package runtime

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	coreruntime "github.com/linanwanttodo/TNT/internal/core/subagent/runtime"
)

func setupInjectorTest(t *testing.T) {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	coreruntime.ClearSubagentRuns()
	previousLoad := coreruntime.LoadSessionByID
	t.Cleanup(func() {
		coreruntime.LoadSessionByID = previousLoad
		coreruntime.ClearSubagentRuns()
		coreruntime.ResetSubagentLedgerForTests()
	})
}

func transcriptHistory(content string) []core.ChatHistoryItem {
	return []core.ChatHistoryItem{{
		Message:      core.ChatMessage{Role: "assistant", Content: content},
		ContextItems: []core.ContextItemWithID{},
	}}
}

func TestReadSubagentTranscriptReadsChildForParent(t *testing.T) {
	setupInjectorTest(t)
	run := coreruntime.CreateSubagentRun(coreruntime.CreateSubagentRunInput{
		SessionID:       "child-1",
		ParentSessionID: "parent-1",
		RealmID:         1,
		Agent:           coreruntime.ModelServiceState{Model: &coreruntime.ModelConfigState{Name: "explore"}},
	})
	status := coreruntime.RunStatusDone
	coreruntime.UpdateSubagentRun(run.RunID, coreruntime.SubagentRunUpdate{Status: &status})
	coreruntime.LoadSessionByID = func(sessionID string) *coreruntime.SubagentSession {
		return &coreruntime.SubagentSession{
			SessionID:               "child-1",
			ParentSessionID:         "parent-1",
			SubagentType:            "explore",
			History:                 transcriptHistory("report"),
			PendingSubagentMessages: []string{},
		}
	}
	result := coreruntime.ReadSubagentTranscript("child-1", "parent-1")
	if result == nil {
		t.Fatal("transcript nil")
	}
	if result.SessionID != "child-1" || result.Status != "done" || len(result.Messages) != 1 {
		t.Fatalf("result = %#v", result)
	}
	if result.Messages[0].Message.Role != "assistant" || result.Messages[0].Message.Content != "report" {
		t.Fatalf("message = %#v", result.Messages[0])
	}
}

func TestReadSubagentTranscriptDoesNotExposeForeignParent(t *testing.T) {
	setupInjectorTest(t)
	coreruntime.LoadSessionByID = func(sessionID string) *coreruntime.SubagentSession {
		return &coreruntime.SubagentSession{
			SessionID:       "child-1",
			ParentSessionID: "foreign-parent",
			SubagentType:    "explore",
			History:         transcriptHistory("secret"),
		}
	}
	if result := coreruntime.ReadSubagentTranscript("child-1", "parent-1"); result != nil {
		t.Fatalf("result = %#v", result)
	}
}

func TestReadSubagentTranscriptDoesNotTreatRootSessionAsChild(t *testing.T) {
	setupInjectorTest(t)
	coreruntime.LoadSessionByID = func(sessionID string) *coreruntime.SubagentSession {
		return &coreruntime.SubagentSession{
			SessionID: "root-1",
			History:   transcriptHistory("private"),
		}
	}
	if result := coreruntime.ReadSubagentTranscript("root-1", "parent-1"); result != nil {
		t.Fatalf("result = %#v", result)
	}
}
