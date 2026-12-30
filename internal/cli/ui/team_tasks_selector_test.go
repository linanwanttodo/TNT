// 团队任务选择器测试：列表导航、详情、依赖展示与任务状态更新。
//
// 来源：extensions/cli/src/ui/TeamTasksSelector.test.tsx
package ui

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTeamTasksSelector(t *testing.T) {
	t18SetLocale(t, "en")
	tasks := []TeamTaskView{
		{
			TaskID:      "task-1",
			Subject:     "Inspect isolation",
			Description: "Verify child tools use the worktree.",
			Status:      "pending",
			DependsOn:   []string{},
			Blocked:     false,
			CreatedAt:   "2026-11-27T00:00:00.000Z",
			UpdatedAt:   "2026-11-27T00:00:00.000Z",
		},
		{
			TaskID:    "task-2",
			Subject:   "Run verification",
			Status:    "pending",
			DependsOn: []string{"task-1"},
			Blocked:   true,
			CreatedAt: "2026-11-27T00:00:00.000Z",
			UpdatedAt: "2026-11-27T00:00:00.000Z",
		},
	}
	type updateCall struct {
		taskID string
		status string
		owner  string
	}
	calls := make([]updateCall, 0, 2)
	onCancel := 0
	selector := NewTeamTasksSelector(TeamTasksSelectorOptions{
		RunID:     "team-1",
		ListTasks: func(runID string) []TeamTaskView { return tasks },
		Members:   func() []string { return []string{"alpha", "beta"} },
		UpdateTask: func(taskID, status, owner string) (string, error) {
			calls = append(calls, updateCall{taskID: taskID, status: status, owner: owner})
			updated := tasks[0]
			updated.Status = status
			updated.Owner = owner
			data, _ := json.Marshal(updated)
			return string(data), nil
		},
		OnCancel: func() { onCancel++ },
	})
	defer selector.Close()

	frame := strings.Join(selector.Lines(), "\n")
	for _, want := range []string{"Inspect isolation", "Run verification", "blocked"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame missing %q:\n%s", want, frame)
		}
	}

	selector.HandleKey("", InputKey{Name: "down"})
	frame = strings.Join(selector.Lines(), "\n")
	if !strings.Contains(frame, ">  pending     Run verification") {
		t.Fatalf("down did not select task-2:\n%s", frame)
	}
	selector.HandleKey("", InputKey{Name: "enter"})
	frame = strings.Join(selector.Lines(), "\n")
	if !strings.Contains(frame, "Depends on: task-1") {
		t.Fatalf("detail missing dependency:\n%s", frame)
	}
	selector.HandleKey("b", InputKey{})
	frame = strings.Join(selector.Lines(), "\n")
	if !strings.Contains(frame, "Up/Down to navigate") {
		t.Fatalf("b did not return to list:\n%s", frame)
	}
	selector.HandleKey("", InputKey{Name: "up"})
	frame = strings.Join(selector.Lines(), "\n")
	if !strings.Contains(frame, ">  pending     Inspect isolation") {
		t.Fatalf("up did not select task-1:\n%s", frame)
	}
	selector.HandleKey("", InputKey{Name: "enter"})
	frame = strings.Join(selector.Lines(), "\n")
	if !strings.Contains(frame, "Verify child tools use the worktree.") {
		t.Fatalf("detail missing description:\n%s", frame)
	}
	selector.HandleKey(" ", InputKey{Name: "space"})
	if len(calls) != 1 || calls[0].taskID != "task-1" || calls[0].status != "in_progress" || calls[0].owner != "alpha" {
		t.Fatalf("first update call = %+v", calls)
	}
	selector.HandleKey("c", InputKey{})
	if len(calls) != 2 || calls[1].taskID != "task-1" || calls[1].status != "completed" || calls[1].owner != "alpha" {
		t.Fatalf("second update call = %+v", calls)
	}

	t.Run("closes with Escape", func(t *testing.T) {
		freshCancel := 0
		fresh := NewTeamTasksSelector(TeamTasksSelectorOptions{
			RunID:     "team-1",
			ListTasks: func(runID string) []TeamTaskView { return tasks },
			Members:   func() []string { return []string{"alpha", "beta"} },
			OnCancel:  func() { freshCancel++ },
		})
		defer fresh.Close()
		fresh.HandleKey("", InputKey{Name: "escape"})
		if freshCancel != 1 {
			t.Fatalf("onCancel called %d times, want 1", freshCancel)
		}
	})
	_ = onCancel
}
