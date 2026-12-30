// 任务板归一与格式化测试。
//
// 来源：extensions/cli/src/services/taskBoard.test.ts
package services

import (
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/subagent/runtime"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func taskBoardJob(overrides coreservices.BackgroundJob) coreservices.BackgroundJob {
	job := coreservices.BackgroundJob{
		ID:      "bg-1",
		Status:  "running",
		Kind:    "shell",
		Command: "npm test",
		Output:  "",
	}
	if overrides.ID != "" {
		job.ID = overrides.ID
	}
	if overrides.Status != "" {
		job.Status = overrides.Status
	}
	if overrides.Command != "" {
		job.Command = overrides.Command
	}
	return job
}

func TestTaskBoard(t *testing.T) {
	t.Run("normalizes todos, jobs and team tasks into one list", func(t *testing.T) {
		items := ProjectTaskBoard(BoardInput{
			Todos: []tools.Todo{{ID: 1, Text: "write the parser", Done: false}},
			Jobs:  []coreservices.BackgroundJob{taskBoardJob(coreservices.BackgroundJob{})},
			Tasks: []core.TeamTaskView{{
				TeamTask: core.TeamTask{
					TaskID:  "t1",
					Subject: "review the parser",
					Status:  "in_progress",
					Owner:   "reviewer",
				},
				Blocked: false,
			}},
		})

		want := []BoardItem{
			{ID: "todo-1", Source: "todo", Title: "write the parser", Status: "pending", Cancelable: false},
			{ID: "bg-1", Source: "job", Title: "npm test", Status: "active", Cancelable: true},
			{ID: "task-t1", Source: "team", Title: "review the parser", Status: "active", Cancelable: false},
		}
		if !reflect.DeepEqual(items, want) {
			t.Fatalf("items = %+v, want %+v", items, want)
		}
	})

	t.Run("maps terminal job states and completed todos", func(t *testing.T) {
		items := ProjectTaskBoard(BoardInput{
			Todos: []tools.Todo{{ID: 2, Text: "done", Done: true}},
			Jobs: []coreservices.BackgroundJob{
				taskBoardJob(coreservices.BackgroundJob{ID: "bg-2", Status: "completed"}),
				taskBoardJob(coreservices.BackgroundJob{ID: "bg-3", Status: "failed"}),
				taskBoardJob(coreservices.BackgroundJob{ID: "bg-4", Status: "cancelled"}),
			},
		})
		statuses := make([]string, 0, len(items))
		cancelable := 0
		for _, item := range items {
			statuses = append(statuses, item.Status)
			if item.Cancelable {
				cancelable++
			}
		}
		want := []string{"done", "done", "failed", "failed"}
		if !reflect.DeepEqual(statuses, want) {
			t.Fatalf("statuses = %v, want %v", statuses, want)
		}
		if cancelable != 0 {
			t.Fatalf("cancelable = %d, want 0", cancelable)
		}
	})

	t.Run("formats an empty board and a populated one", func(t *testing.T) {
		if got := FormatTaskBoard([]BoardItem{}); got != "No tasks or jobs." {
			t.Fatalf("empty board = %q", got)
		}
		items := []BoardItem{{
			ID: "todo-1", Source: "todo", Title: "write", Status: "pending", Cancelable: false,
		}}
		formatted := FormatTaskBoard(items)
		if !strings.Contains(formatted, "todo") || !strings.Contains(formatted, "write") {
			t.Fatalf("formatted = %q, want todo and write", formatted)
		}
	})

	t.Run("maps delegated runs alongside todos, jobs and team tasks", func(t *testing.T) {
		items := ProjectTaskBoard(BoardInput{
			Subagents: []BoardSubagentRun{
				{RunID: "run-1", AgentType: "reviewer", Status: runtime.SubagentRunStatus("running")},
				{RunID: "run-2", AgentType: "tester", Status: runtime.SubagentRunStatus("waiting_input")},
				{RunID: "run-3", AgentType: "fixer", Status: runtime.SubagentRunStatus("done")},
				{RunID: "run-4", AgentType: "explorer", Status: runtime.SubagentRunStatus("failed")},
			},
		})
		want := []BoardItem{
			{ID: "subagent-run-1", Source: "subagent", Title: "reviewer", Status: "active", Cancelable: false},
			{ID: "subagent-run-2", Source: "subagent", Title: "tester", Status: "pending", Cancelable: false},
			{ID: "subagent-run-3", Source: "subagent", Title: "fixer", Status: "done", Cancelable: false},
			{ID: "subagent-run-4", Source: "subagent", Title: "explorer", Status: "failed", Cancelable: false},
		}
		if !reflect.DeepEqual(items, want) {
			t.Fatalf("items = %+v, want %+v", items, want)
		}
		formatted := FormatTaskBoard(items)
		if !strings.Contains(formatted, "subagent") || !strings.Contains(formatted, "reviewer") {
			t.Fatalf("formatted = %q, want subagent and reviewer", formatted)
		}
	})
}
