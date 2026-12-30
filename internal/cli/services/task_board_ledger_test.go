// 任务板的委派运行账本来源测试：只投影当前会话的子运行。
//
// 来源：extensions/cli/src/services/taskBoard.ledger.test.ts
package services

import (
	"reflect"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/subagent/runtime"
)

func TestTaskBoardLedgerSource(t *testing.T) {
	t.Run("projects the current session's delegated runs from the ledger", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		runtime.ResetSubagentLedgerForTests()
		t.Cleanup(runtime.ResetSubagentLedgerForTests)

		now := time.Now().UnixMilli()
		runtime.UpsertSubagentLedgerEntry(runtime.SubagentRunLedgerEntry{
			RunID:           "run-board-1",
			SessionID:       "child-board-1",
			ParentSessionID: "board-session",
			RealmID:         1,
			AgentType:       "reviewer",
			CreatedAt:       now,
			UpdatedAt:       now,
			Status:          "running",
			PendingMessages: []string{},
		})
		runtime.UpsertSubagentLedgerEntry(runtime.SubagentRunLedgerEntry{
			RunID:           "run-other-1",
			SessionID:       "child-other-1",
			ParentSessionID: "other-session",
			RealmID:         1,
			AgentType:       "outsider",
			CreatedAt:       now,
			UpdatedAt:       now,
			Status:          "running",
			PendingMessages: []string{},
		})

		items := BuildTaskBoard(nil, "board-session")

		want := []BoardItem{
			{ID: "subagent-run-board-1", Source: "subagent", Title: "reviewer", Status: "active", Cancelable: false},
		}
		if !reflect.DeepEqual(items, want) {
			t.Fatalf("items = %+v, want %+v", items, want)
		}
	})
}
