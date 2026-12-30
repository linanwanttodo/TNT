// 任务板的会话隔离测试：每个会话只看到并只能停止自己的工作。
//
// 来源：extensions/cli/src/services/taskBoard.sessionIsolation.test.ts
package services

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/subagent/runtime"
)

const (
	taskBoardSessionA = "board-session-a"
	taskBoardSessionB = "board-session-b"
)

// historyWithTodo 构造带一条 todo 的历史，形状与 Todo 工具结果留下的一致：
// 列表生活在工具结果里，重放能再次找到它。
func historyWithTodo(text string) []core.ChatHistoryItem {
	payload, err := json.Marshal(map[string]any{
		"action": "add",
		"todos":  []map[string]any{{"id": 1, "text": text, "done": false}},
		"nextId": 2,
	})
	if err != nil {
		panic(err)
	}
	return []core.ChatHistoryItem{{
		Message:      core.ChatMessage{Role: "assistant", Content: ""},
		ContextItems: []core.ContextItemWithID{},
		ToolCallStates: []core.ToolCallState{{
			ToolCall: core.ToolCall{Function: core.ToolCallFunction{Name: "Todo"}},
			Output: []core.ContextItem{{
				Content: "tnt-todo:" + string(payload),
			}},
		}},
	}}
}

func ledgerEntry(runID, parentSessionID, agentType string) {
	now := time.Now().UnixMilli()
	runtime.UpsertSubagentLedgerEntry(runtime.SubagentRunLedgerEntry{
		RunID:           runID,
		SessionID:       "child-" + runID,
		ParentSessionID: parentSessionID,
		RealmID:         1,
		AgentType:       agentType,
		CreatedAt:       now,
		UpdatedAt:       now,
		Status:          "running",
		PendingMessages: []string{},
	})
}

func TestTaskBoardSessionIsolation(t *testing.T) {
	t.Run("lists the work of its own session only", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		runtime.ResetSubagentLedgerForTests()
		service := coreservices.BackgroundJobServiceInstance
		t.Cleanup(func() {
			runtime.ResetSubagentLedgerForTests()
			service.KillAllJobs()
		})

		jobA := service.CreateJob("npm test", "shell", taskBoardSessionA)
		jobB := service.CreateJob("rm -rf build", "shell", taskBoardSessionB)
		if jobA == nil || jobB == nil {
			t.Fatalf("CreateJob returned nil")
		}
		ledgerEntry("run-a", taskBoardSessionA, "reviewer")
		ledgerEntry("run-b", taskBoardSessionB, "outsider")

		boardA := BuildTaskBoard(historyWithTodo("write the parser"), taskBoardSessionA)
		boardB := BuildTaskBoard(historyWithTodo("ship the release"), taskBoardSessionB)

		idsA := []string{}
		idsB := []string{}
		for _, item := range boardA {
			idsA = append(idsA, item.ID)
		}
		for _, item := range boardB {
			idsB = append(idsB, item.ID)
		}
		if !reflect.DeepEqual(idsA, []string{"todo-1", jobA.ID, "subagent-run-a"}) {
			t.Fatalf("boardA ids = %v", idsA)
		}
		if !reflect.DeepEqual(idsB, []string{"todo-1", jobB.ID, "subagent-run-b"}) {
			t.Fatalf("boardB ids = %v", idsB)
		}

		titlesA := []string{}
		for _, item := range boardA {
			titlesA = append(titlesA, item.Title)
		}
		contained := func(haystack []string, needle string) bool {
			for _, item := range haystack {
				if item == needle {
					return true
				}
			}
			return false
		}
		if !contained(titlesA, "write the parser") {
			t.Fatalf("titlesA = %v, want write the parser", titlesA)
		}
		for _, absent := range []string{"ship the release", "rm -rf build", "outsider"} {
			if contained(titlesA, absent) {
				t.Fatalf("titlesA = %v, should not contain %q", titlesA, absent)
			}
		}
	})

	t.Run("stops a job only for the session that owns it", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		service := coreservices.BackgroundJobServiceInstance
		t.Cleanup(service.KillAllJobs)

		jobA := service.CreateJob("npm test", "shell", taskBoardSessionA)
		jobB := service.CreateJob("rm -rf build", "shell", taskBoardSessionB)
		if jobA == nil || jobB == nil {
			t.Fatalf("CreateJob returned nil")
		}

		if service.CancelJob(jobB.ID, taskBoardSessionA) {
			t.Fatalf("cancelJob for wrong session = true, want false")
		}
		if got := service.GetJobForSession(jobB.ID, taskBoardSessionB); got == nil || got.Status != "pending" {
			t.Fatalf("jobB = %+v, want pending", got)
		}

		if !service.CancelJob(jobA.ID, taskBoardSessionA) {
			t.Fatalf("cancelJob for owning session = false, want true")
		}
		if got := service.GetJobForSession(jobA.ID, taskBoardSessionA); got == nil || got.Status != "cancelled" {
			t.Fatalf("jobA = %+v, want cancelled", got)
		}
	})
}
