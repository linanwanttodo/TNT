// 任务板：把主 agent 的 todos、后台任务、团队共享任务与委派子 agent 运行
// 归一成同一份四态列表，并保留来源，界面用一张表展示"还有什么在跑"。
//
// 来源：extensions/cli/src/services/taskBoard.ts
package services

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/subagent/runtime"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

// BoardSource 是任务条目的来源。
type BoardSource = string

// BoardStatus 是任务条目的归一状态。
type BoardStatus = string

const (
	BoardSourceTodo     BoardSource = "todo"
	BoardSourceJob      BoardSource = "job"
	BoardSourceTeam     BoardSource = "team"
	BoardSourceSubagent BoardSource = "subagent"

	BoardStatusPending BoardStatus = "pending"
	BoardStatusActive  BoardStatus = "active"
	BoardStatusDone    BoardStatus = "done"
	BoardStatusFailed  BoardStatus = "failed"
)

// BoardItem 是任务板的一行。
type BoardItem struct {
	ID     string      `json:"id"`
	Source BoardSource `json:"source"`
	Title  string      `json:"title"`
	Status BoardStatus `json:"status"`
	// Cancelable 表示界面能否从任务板直接停止该项。
	Cancelable bool `json:"cancelable"`
}

// BoardSubagentRun 是任务板需要的委派运行字段子集。
type BoardSubagentRun struct {
	RunID     string
	AgentType string
	Status    runtime.SubagentRunStatus
}

// BoardInput 是项目输入：四个来源各自可缺省。
type BoardInput struct {
	Todos     []tools.Todo
	Jobs      []coreservices.BackgroundJob
	Tasks     []core.TeamTaskView
	Subagents []BoardSubagentRun
}

func todoStatus(todo tools.Todo) BoardStatus {
	if todo.Done {
		return BoardStatusDone
	}
	return BoardStatusPending
}

func jobStatus(job coreservices.BackgroundJob) BoardStatus {
	switch job.Status {
	case "pending":
		return BoardStatusPending
	case "running":
		return BoardStatusActive
	case "completed":
		return BoardStatusDone
	case "failed", "cancelled":
		return BoardStatusFailed
	default:
		return BoardStatusPending
	}
}

func teamStatus(task core.TeamTaskView) BoardStatus {
	switch task.Status {
	case "pending":
		return BoardStatusPending
	case "in_progress":
		return BoardStatusActive
	case "completed":
		return BoardStatusDone
	default:
		return BoardStatusPending
	}
}

func subagentStatus(status runtime.SubagentRunStatus) BoardStatus {
	switch status {
	case "pending", "waiting_input":
		return BoardStatusPending
	case "running":
		return BoardStatusActive
	case "done":
		return BoardStatusDone
	case "failed", "cancelled":
		return BoardStatusFailed
	default:
		return BoardStatusPending
	}
}

// ProjectTaskBoard 把四个来源归一成同一张列表。
func ProjectTaskBoard(input BoardInput) []BoardItem {
	items := []BoardItem{}
	for _, todo := range input.Todos {
		items = append(items, BoardItem{
			ID:         fmt.Sprintf("todo-%d", todo.ID),
			Source:     BoardSourceTodo,
			Title:      todo.Text,
			Status:     todoStatus(todo),
			Cancelable: false,
		})
	}
	for _, job := range input.Jobs {
		items = append(items, BoardItem{
			ID:         job.ID,
			Source:     BoardSourceJob,
			Title:      job.Command,
			Status:     jobStatus(job),
			Cancelable: job.Status == "running" || job.Status == "pending",
		})
	}
	for _, task := range input.Tasks {
		items = append(items, BoardItem{
			ID:         "task-" + task.TaskID,
			Source:     BoardSourceTeam,
			Title:      task.Subject,
			Status:     teamStatus(task),
			Cancelable: false,
		})
	}
	for _, run := range input.Subagents {
		items = append(items, BoardItem{
			ID:         "subagent-" + run.RunID,
			Source:     BoardSourceSubagent,
			Title:      run.AgentType,
			Status:     subagentStatus(run.Status),
			Cancelable: false,
		})
	}
	return items
}

const maxSubagentBoardItems = 20

// BuildTaskBoard 收集一个会话的四个实时来源。每个来源都按所属会话过滤：
// 后台任务服务是进程级单例，账本把多个会话的委派运行放在一个文件里，
// 一个宿主进程可能同时服务多个会话；不过滤会把别人的工作列进来并误停。
func BuildTaskBoard(history []core.ChatHistoryItem, sessionIDArgs ...string) []BoardItem {
	sessionID := session.GetCurrentSessionID()
	if len(sessionIDArgs) > 0 && sessionIDArgs[0] != "" {
		sessionID = sessionIDArgs[0]
	}

	todos, _ := tools.ReadTodoState(history)

	tasks := []core.TeamTaskView{}
	if runID := session.GetCurrentTeamRunID(sessionID); runID != "" {
		tasks = session.ListTeamTasks(runID, sessionID)
	}

	entries := runtime.ListSubagentLedger(sessionID)
	if len(entries) > maxSubagentBoardItems {
		entries = entries[:maxSubagentBoardItems]
	}
	subagents := make([]BoardSubagentRun, 0, len(entries))
	for _, entry := range entries {
		subagents = append(subagents, BoardSubagentRun{
			RunID:     entry.RunID,
			AgentType: entry.AgentType,
			Status:    entry.Status,
		})
	}

	return ProjectTaskBoard(BoardInput{
		Todos:     todos,
		Jobs:      coreservices.BackgroundJobServiceInstance.GetJobsForSession(sessionID),
		Tasks:     tasks,
		Subagents: subagents,
	})
}

// FormatTaskBoard 把任务板渲染成对齐的文本表格。
func FormatTaskBoard(items []BoardItem) string {
	if len(items) == 0 {
		return "No tasks or jobs."
	}
	width := 4
	for _, item := range items {
		if length := len([]rune(item.Title)); length > width {
			width = length
		}
	}
	if width > 80 {
		width = 80
	}
	lines := make([]string, 0, len(items))
	for _, item := range items {
		titleRunes := []rune(item.Title)
		if len(titleRunes) > width {
			titleRunes = titleRunes[:width]
		}
		lines = append(lines, fmt.Sprintf("%s %s  %s  %s",
			padEnd(item.Status, 7),
			padEnd(item.Source, 8),
			padEnd(string(titleRunes), width),
			item.ID,
		))
	}
	return strings.Join(lines, "\n")
}

func padEnd(value string, width int) string {
	length := len([]rune(value))
	if length >= width {
		return value
	}
	return value + strings.Repeat(" ", width-length)
}
