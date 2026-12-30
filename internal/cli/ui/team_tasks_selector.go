// 团队任务选择器：列出当前团队 run 的任务，查看详情并领取/完成任务。
// TS 版是 Ink 组件；Go 版保留同一状态机、按键语义与文本渲染。
//
// 来源：extensions/cli/src/ui/TeamTasksSelector.tsx
package ui

import (
	"fmt"
	"strings"
)

// TeamTaskView 是任务选择器展示的任务视图（对应 core 的 TeamTaskView）。
type TeamTaskView struct {
	TaskID      string   `json:"taskId"`
	Subject     string   `json:"subject"`
	Description string   `json:"description,omitempty"`
	Status      string   `json:"status"`
	Owner       string   `json:"owner,omitempty"`
	DependsOn   []string `json:"dependsOn"`
	Blocked     bool     `json:"blocked"`
	CreatedAt   string   `json:"createdAt"`
	UpdatedAt   string   `json:"updatedAt"`
}

// TeamTasksSelectorOptions 注入数据源与回调。
type TeamTasksSelectorOptions struct {
	RunID      string
	ListTasks  func(runID string) []TeamTaskView
	Members    func() []string
	UpdateTask func(taskID, status, owner string) (string, error)
	Subscribe  func(refresh func()) func()
	OnCancel   func()
}

// TeamTasksSelector 是任务选择器模型。
type TeamTasksSelector struct {
	opts TeamTasksSelectorOptions

	tasks         []TeamTaskView
	members       []string
	selectedIndex int
	memberIndex   int
	detail        bool
	busy          bool
	message       string
	unsubscribe   func()
}

// NewTeamTasksSelector 创建选择器并拉取一次任务与成员。
func NewTeamTasksSelector(opts TeamTasksSelectorOptions) *TeamTasksSelector {
	s := &TeamTasksSelector{opts: opts}
	s.Refresh()
	if opts.Subscribe != nil {
		s.unsubscribe = opts.Subscribe(s.Refresh)
	}
	return s
}

// Close 释放订阅。
func (s *TeamTasksSelector) Close() {
	if s.unsubscribe != nil {
		s.unsubscribe()
		s.unsubscribe = nil
	}
}

// Refresh 重新读取任务列表与成员名。
func (s *TeamTasksSelector) Refresh() {
	if s.opts.RunID == "" {
		return
	}
	if s.opts.ListTasks != nil {
		s.tasks = s.opts.ListTasks(s.opts.RunID)
	}
	if s.opts.Members != nil {
		s.members = s.opts.Members()
	}
}

func (s *TeamTasksSelector) selected() *TeamTaskView {
	if s.selectedIndex < 0 || s.selectedIndex >= len(s.tasks) {
		return nil
	}
	return &s.tasks[s.selectedIndex]
}

func (s *TeamTasksSelector) owner() string {
	if s.memberIndex >= 0 && s.memberIndex < len(s.members) {
		return s.members[s.memberIndex]
	}
	return "lead"
}

func (s *TeamTasksSelector) canUpdate() bool {
	sel := s.selected()
	return sel != nil && !sel.Blocked && sel.Status != "completed"
}

func (s *TeamTasksSelector) updateSelected(status string) {
	sel := s.selected()
	if s.opts.RunID == "" || sel == nil || !s.canUpdate() || s.busy {
		return
	}
	s.busy = true
	s.message = ""
	if s.opts.UpdateTask != nil {
		text, err := s.opts.UpdateTask(sel.TaskID, status, s.owner())
		if err != nil {
			s.message = err.Error()
		} else {
			s.message = text
			s.Refresh()
		}
	}
	s.busy = false
}

// HandleKey 处理一个按键；返回是否消费。
func (s *TeamTasksSelector) HandleKey(input string, key InputKey) bool {
	if s.busy {
		return false
	}
	if key.Name == "escape" || (key.Ctrl && input == "c") {
		if s.detail {
			s.detail = false
		} else if s.opts.OnCancel != nil {
			s.opts.OnCancel()
		}
		return true
	}
	if s.detail && s.selected() != nil {
		switch {
		case input == "b":
			s.detail = false
			return true
		case key.Name == "left" || key.Name == "right":
			if len(s.members) > 0 {
				delta := 1
				if key.Name == "left" {
					delta = -1
				}
				s.memberIndex = (s.memberIndex + delta + len(s.members)) % len(s.members)
			}
			return true
		case input == " " || key.Name == "space":
			s.updateSelected("in_progress")
			return true
		case input == "c":
			s.updateSelected("completed")
			return true
		}
		return false
	}
	if len(s.tasks) == 0 {
		return false
	}
	switch {
	case key.Name == "up":
		s.selectedIndex = (s.selectedIndex - 1 + len(s.tasks)) % len(s.tasks)
		return true
	case key.Name == "down":
		s.selectedIndex = (s.selectedIndex + 1) % len(s.tasks)
		return true
	case input == "r":
		s.Refresh()
		s.message = "Refreshed."
		return true
	case key.Name == "enter":
		s.detail = true
		return true
	}
	return false
}

func (s *TeamTasksSelector) summary() string {
	completed := 0
	active := 0
	for _, task := range s.tasks {
		if task.Status == "completed" {
			completed++
		}
		if task.Status == "in_progress" {
			active++
		}
	}
	return fmt.Sprintf("%d/%d completed, %d active", completed, len(s.tasks), active)
}

// Lines 返回当前帧的逐行文本（颜色由调用方主题渲染）。
func (s *TeamTasksSelector) Lines() []string {
	if s.opts.RunID == "" {
		return []string{"Team Tasks", "No active team run.", "Esc to return"}
	}
	if len(s.tasks) == 0 {
		return []string{"Team Tasks", "No tasks in this team run.", "r to refresh, Esc to return"}
	}
	if s.detail && s.selected() != nil {
		sel := s.selected()
		lines := []string{
			"Team Task",
			s.summary(),
			" ",
			sel.Subject,
			"ID: " + sel.TaskID,
			sel.Status,
		}
		if sel.Blocked {
			lines[len(lines)-1] += " (blocked)"
		}
		owner := sel.Owner
		if owner == "" {
			owner = "unassigned"
		}
		lines = append(lines, "Owner: "+owner)
		if len(sel.DependsOn) > 0 {
			lines = append(lines, "Depends on: "+strings.Join(sel.DependsOn, ", "))
		}
		if sel.Description != "" {
			lines = append(lines, "Description", sel.Description)
		}
		lines = append(lines, "Act as: "+s.owner()+" (left/right to choose)")
		lines = append(lines, "Space to claim, c to complete, b/Esc to return")
		if sel.Blocked {
			lines = append(lines, "Complete the dependencies before changing this task.")
		}
		if s.message != "" {
			lines = append(lines, s.message)
		}
		return lines
	}

	lines := []string{
		"Team Tasks",
		s.summary(),
		"Up/Down to navigate, Enter for details, r to refresh, Esc to return",
		" ",
	}
	for i, task := range s.tasks {
		cursor := "  "
		if i == s.selectedIndex {
			cursor = "> "
		}
		row := cursor + " " + fmt.Sprintf("%-11s", task.Status) + " " + task.Subject
		if task.Owner != "" {
			row += " @" + task.Owner
		}
		if task.Blocked {
			row += " blocked"
		}
		lines = append(lines, row)
	}
	if s.message != "" {
		lines = append(lines, s.message)
	}
	return lines
}
