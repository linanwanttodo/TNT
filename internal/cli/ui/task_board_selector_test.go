// 任务板选择器测试：合并列表渲染与按 x 取消指定会话的后台任务。
//
// 来源：extensions/cli/src/ui/TaskBoardSelector.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/core"
)

func TestTaskBoardSelector(t *testing.T) {
	t18SetLocale(t, "en")

	items := []services.BoardItem{
		{ID: "bg-1", Source: "job", Title: "npm test", Status: "active", Cancelable: true},
		{ID: "todo-1", Source: "todo", Title: "write the parser", Status: "pending", Cancelable: false},
		{ID: "team-1", Source: "team", Title: "review the parser", Status: "active", Cancelable: false},
		{ID: "subagent-run-1", Source: "subagent", Title: "reviewer", Status: "active", Cancelable: false},
	}
	previousBuild := taskBoardBuild
	previousSession := taskBoardSessionID
	previousCancel := taskBoardCancelJob
	t.Cleanup(func() {
		taskBoardBuild = previousBuild
		taskBoardSessionID = previousSession
		taskBoardCancelJob = previousCancel
	})
	taskBoardBuild = func(history []core.ChatHistoryItem, sessionID string) []services.BoardItem {
		return items
	}
	taskBoardSessionID = func() string { return "test-session" }
	cancelCalls := 0
	cancelJobID := ""
	cancelSessionID := ""
	taskBoardCancelJob = func(jobID, sessionID string) bool {
		cancelCalls++
		cancelJobID = jobID
		cancelSessionID = sessionID
		return true
	}

	t.Run("renders todos, jobs and team tasks in one list", func(t *testing.T) {
		selector := NewTaskBoardSelector(TaskBoardSelectorProps{})
		frame := selector.View()
		for _, want := range []string{"Task Board (4)", "write the parser", "npm test", "review the parser", "subagent", "reviewer"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
	})

	t.Run("cancels a job for the session that owns it", func(t *testing.T) {
		selector := NewTaskBoardSelector(TaskBoardSelectorProps{})
		t18Send(selector, "x")
		if cancelCalls != 1 {
			t.Fatalf("cancel called %d times, want 1", cancelCalls)
		}
		if cancelJobID != "bg-1" || cancelSessionID != "test-session" {
			t.Fatalf("cancel args = (%q, %q), want (bg-1, test-session)", cancelJobID, cancelSessionID)
		}
	})
}
