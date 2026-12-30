// 团队任务工具：创建/列出/认领/完成依赖任务，hook 阻断时不得改动共享列表。
// 来源：extensions/cli/src/tools/teamTasks.test.ts
package tools_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

type memoryTeamTasks struct {
	tasks []tools.TeamTask
}

func (m *memoryTeamTasks) isBlocked(task tools.TeamTask) bool {
	for _, dep := range task.DependsOn {
		for _, other := range m.tasks {
			if other.TaskID == dep && other.Status != "completed" {
				return true
			}
		}
	}
	return false
}

func (m *memoryTeamTasks) withBlocked(task tools.TeamTask) tools.TeamTask {
	task.Blocked = m.isBlocked(task)
	return task
}

func (m *memoryTeamTasks) install() {
	tools.GetCurrentTeamRunIDProvider = func() string { return "team-run-1" }
	tools.CurrentDispatchAgentTypeProvider = func() string { return "" }
	tools.CreateTeamTaskHook = func(runID string, input tools.CreateTeamTaskInput) *tools.TeamTask {
		task := tools.TeamTask{
			TaskID:      input.TaskID,
			Subject:     input.Subject,
			Description: input.Description,
			Status:      "pending",
			DependsOn:   input.DependsOn,
		}
		if task.DependsOn == nil {
			task.DependsOn = []string{}
		}
		m.tasks = append(m.tasks, task)
		view := m.withBlocked(task)
		return &view
	}
	tools.ListTeamTasksHook = func(runID string) []tools.TeamTask {
		out := make([]tools.TeamTask, len(m.tasks))
		for i, task := range m.tasks {
			out[i] = m.withBlocked(task)
		}
		return out
	}
	tools.GetTeamTaskHook = func(runID, taskID string) *tools.TeamTask {
		for _, task := range m.tasks {
			if task.TaskID == taskID {
				view := m.withBlocked(task)
				return &view
			}
		}
		return nil
	}
	tools.ClaimTeamTaskHook = func(runID, taskID, owner string) *tools.TeamTask {
		for i := range m.tasks {
			if m.tasks[i].TaskID == taskID {
				m.tasks[i].Status = "in_progress"
				m.tasks[i].Owner = owner
				view := m.withBlocked(m.tasks[i])
				return &view
			}
		}
		return nil
	}
	tools.CompleteTeamTaskHook = func(runID, taskID, owner string) *tools.TeamTask {
		for i := range m.tasks {
			if m.tasks[i].TaskID == taskID {
				m.tasks[i].Status = "completed"
				m.tasks[i].Owner = owner
				view := m.withBlocked(m.tasks[i])
				return &view
			}
		}
		return nil
	}
}

func resetTeamTaskHooks() {
	tools.GetCurrentTeamRunIDProvider = nil
	tools.CreateTeamTaskHook = nil
	tools.ListTeamTasksHook = nil
	tools.GetTeamTaskHook = nil
	tools.ClaimTeamTaskHook = nil
	tools.CompleteTeamTaskHook = nil
	tools.FireTaskCreatedHook = nil
	tools.FireTaskCompletedHook = nil
	tools.CurrentDispatchAgentTypeProvider = nil
}

func runTaskTool(t *testing.T, tool *tools.Tool, args map[string]any) string {
	t.Helper()
	result, err := tool.Run(args, nil)
	if err != nil {
		t.Fatal(err)
	}
	return tools.ToolResultContent(result)
}

func TestTeamTaskTools(t *testing.T) {
	defer resetTeamTaskHooks()

	t.Run("creates, lists, assigns and completes dependent tasks", func(t *testing.T) {
		store := &memoryTeamTasks{}
		store.install()
		firstRaw := runTaskTool(t, tools.TaskCreateTool, map[string]any{"subject": "Implement", "description": "Route"})
		var first tools.TeamTask
		if err := json.Unmarshal([]byte(firstRaw), &first); err != nil {
			t.Fatalf("first = %s (%v)", firstRaw, err)
		}
		secondRaw := runTaskTool(t, tools.TaskCreateTool, map[string]any{"subject": "Verify", "depends_on": []any{first.TaskID}})
		var second tools.TeamTask
		if err := json.Unmarshal([]byte(secondRaw), &second); err != nil {
			t.Fatalf("second = %s (%v)", secondRaw, err)
		}
		var listed []tools.TeamTask
		if err := json.Unmarshal([]byte(runTaskTool(t, tools.TaskListTool, map[string]any{})), &listed); err != nil {
			t.Fatal(err)
		}
		if len(listed) != 2 || listed[0].TaskID != first.TaskID || listed[0].Blocked || listed[1].TaskID != second.TaskID || !listed[1].Blocked {
			t.Fatalf("listed = %+v", listed)
		}
		blocked := runTaskTool(t, tools.TaskUpdateTool, map[string]any{"task_id": second.TaskID, "status": "in_progress", "owner": "tester"})
		if !strings.Contains(strings.ToLower(blocked), "blocked") {
			t.Fatalf("expected blocked message, got %s", blocked)
		}
		var updated tools.TeamTask
		if err := json.Unmarshal([]byte(runTaskTool(t, tools.TaskUpdateTool, map[string]any{"task_id": first.TaskID, "status": "in_progress", "owner": "implementer"})), &updated); err != nil {
			t.Fatal(err)
		}
		if updated.Status != "in_progress" || updated.Owner != "implementer" {
			t.Fatalf("updated = %+v", updated)
		}
		if err := json.Unmarshal([]byte(runTaskTool(t, tools.TaskUpdateTool, map[string]any{"task_id": first.TaskID, "status": "completed", "owner": "implementer"})), &updated); err != nil {
			t.Fatal(err)
		}
		if updated.Status != "completed" {
			t.Fatalf("updated = %+v", updated)
		}
		var got tools.TeamTask
		if err := json.Unmarshal([]byte(runTaskTool(t, tools.TaskGetTool, map[string]any{"task_id": second.TaskID})), &got); err != nil {
			t.Fatal(err)
		}
		if got.Blocked || got.Status != "pending" {
			t.Fatalf("second task = %+v", got)
		}
	})

	t.Run("honors blocking task hooks before changing the shared list", func(t *testing.T) {
		store := &memoryTeamTasks{}
		store.install()
		blocked := true
		reason := "Needs a smaller task."
		tools.FireTaskCreatedHook = func(taskID, subject, description string, signal context.Context) (tools.HookEventResult, error) {
			return tools.HookEventResult{Blocked: blocked, BlockReason: reason}, nil
		}
		tools.FireTaskCompletedHook = func(taskID, subject, description, owner string, signal context.Context) (tools.HookEventResult, error) {
			return tools.HookEventResult{Blocked: blocked, BlockReason: reason}, nil
		}
		if got := runTaskTool(t, tools.TaskCreateTool, map[string]any{"subject": "Too broad"}); !strings.Contains(got, "Needs a smaller task") {
			t.Fatalf("expected block reason, got %s", got)
		}
		listed := runTaskTool(t, tools.TaskListTool, map[string]any{})
		if strings.TrimSpace(listed) != "[]" {
			t.Fatalf("listed = %s, want []", listed)
		}
		blocked = false
		var task tools.TeamTask
		if err := json.Unmarshal([]byte(runTaskTool(t, tools.TaskCreateTool, map[string]any{"subject": "Implement"})), &task); err != nil {
			t.Fatal(err)
		}
		runTaskTool(t, tools.TaskUpdateTool, map[string]any{"task_id": task.TaskID, "status": "in_progress", "owner": "implementer"})
		blocked = true
		reason = "Tests are missing."
		if got := runTaskTool(t, tools.TaskUpdateTool, map[string]any{"task_id": task.TaskID, "status": "completed", "owner": "implementer"}); !strings.Contains(got, "Tests are missing") {
			t.Fatalf("expected block reason, got %s", got)
		}
		var got tools.TeamTask
		if err := json.Unmarshal([]byte(runTaskTool(t, tools.TaskGetTool, map[string]any{"task_id": task.TaskID})), &got); err != nil {
			t.Fatal(err)
		}
		if got.Status != "in_progress" {
			t.Fatalf("status = %q, want in_progress", got.Status)
		}
	})

	t.Run("refuses task work without an active team", func(t *testing.T) {
		resetTeamTaskHooks()
		if got := runTaskTool(t, tools.TaskCreateTool, map[string]any{"subject": "Injected"}); !strings.Contains(strings.ToLower(got), "no active team") {
			t.Fatalf("unexpected: %s", got)
		}
		if got := runTaskTool(t, tools.TaskListTool, map[string]any{}); !strings.Contains(strings.ToLower(got), "no active team") {
			t.Fatalf("unexpected: %s", got)
		}
	})
}
