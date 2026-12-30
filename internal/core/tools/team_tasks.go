// 文件用途：共享团队任务工具（TaskCreate/TaskList/TaskGet/TaskUpdate）：
// 创建带依赖的任务、列出、读取、认领与完成，并在创建/完成时触发 hook 可被阻断。
//
// 来源：core/tools/teamTasks.ts
package tools

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// TeamTask 是共享团队任务（含视图字段 blocked）。
type TeamTask struct {
	TaskID      string   `json:"taskId"`
	Subject     string   `json:"subject"`
	Description string   `json:"description,omitempty"`
	Status      string   `json:"status"`
	Owner       string   `json:"owner,omitempty"`
	DependsOn   []string `json:"dependsOn"`
	CreatedAt   string   `json:"createdAt"`
	UpdatedAt   string   `json:"updatedAt"`
	CompletedAt string   `json:"completedAt,omitempty"`
	Blocked     bool     `json:"blocked"`
}

// CreateTeamTaskInput 是创建团队任务的输入。
type CreateTeamTaskInput struct {
	TaskID      string
	Subject     string
	Description string
	DependsOn   []string
}

// HookEventResult 是任务 hook 的返回（blocked 时携带阻断原因）。
type HookEventResult struct {
	Blocked     bool
	BlockReason string
}

// 以下是 core/session、core/subagent/dispatchScope、core/hooks 的注入点。
// shortcut: core/session/index.ts（batch 14）、core/subagent/dispatchScope.ts（batch 15）、
// core/hooks/fireHook.ts（batch 09）尚未落盘；落盘后接到真实实现。
var (
	GetCurrentTeamRunIDProvider      func() string
	CreateTeamTaskHook               func(runID string, input CreateTeamTaskInput) *TeamTask
	ListTeamTasksHook                func(runID string) []TeamTask
	GetTeamTaskHook                  func(runID, taskID string) *TeamTask
	ClaimTeamTaskHook                func(runID, taskID, owner string) *TeamTask
	CompleteTeamTaskHook             func(runID, taskID, owner string) *TeamTask
	CurrentDispatchAgentTypeProvider func() string
	FireTaskCreatedHook              func(taskID, subject, description string, signal context.Context) (HookEventResult, error)
	FireTaskCompletedHook            func(taskID, subject, description, owner string, signal context.Context) (HookEventResult, error)
)

func activeTeam() string {
	if GetCurrentTeamRunIDProvider == nil {
		return ""
	}
	return GetCurrentTeamRunIDProvider()
}

func noTeam() string {
	return "No active team run. Summon a team before using the task tools."
}

func randomTaskUUIDPrefix() string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	// 与 randomUUID() 相同布局：version 4 与 variant 位。
	buf[6] = (buf[6] & 0x0f) | 0x40
	buf[8] = (buf[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(buf)
	return encoded[:8]
}

func currentDispatchAgentType() string {
	if CurrentDispatchAgentTypeProvider == nil {
		return ""
	}
	return CurrentDispatchAgentTypeProvider()
}

func signalContext(runContext *ToolRunContext) context.Context {
	if runContext != nil && runContext.Signal != nil {
		return runContext.Signal
	}
	return context.Background()
}

func runContextSignal(runContext *ToolRunContext) context.Context {
	if runContext == nil {
		return nil
	}
	return runContext.Signal
}

func jsonString(value any) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

// taskCreateTool 是 TaskCreate 工具定义。
var taskCreateTool = &Tool{
	Name:          TASK_CREATE_TOOL_META.Name,
	DisplayName:   TASK_CREATE_TOOL_META.DisplayName,
	Description:   TASK_CREATE_TOOL_META.Description,
	Readonly:      TASK_CREATE_TOOL_META.Readonly,
	IsBuiltIn:     TASK_CREATE_TOOL_META.IsBuiltIn,
	Interruptible: ToolInterruptibilityNever,
	Parameters:    TASK_CREATE_TOOL_META.Parameters,
	Run: func(args map[string]any, runContext *ToolRunContext) (ToolRunResult, error) {
		runID := activeTeam()
		if runID == "" {
			return noTeam(), nil
		}
		subject := strings.TrimSpace(stringArg(args, "subject"))
		description := ""
		if value, ok := args["description"].(string); ok {
			description = strings.TrimSpace(value)
		}
		taskID := "task-" + randomTaskUUIDPrefix()
		var hook HookEventResult
		if FireTaskCreatedHook != nil {
			if result, err := FireTaskCreatedHook(taskID, subject, description, runContextSignal(runContext)); err == nil {
				hook = result
			}
		}
		if hook.Blocked {
			reason := hook.BlockReason
			if reason == "" {
				reason = "A task hook refused it."
			}
			return "Task creation blocked: " + reason, nil
		}
		var dependsOn []string
		if raw, ok := args["depends_on"].([]any); ok {
			for _, value := range raw {
				if text, ok := value.(string); ok {
					dependsOn = append(dependsOn, text)
				}
			}
		}
		if CreateTeamTaskHook == nil {
			return "Task was not created. Check the subject, dependencies and team status.", nil
		}
		task := CreateTeamTaskHook(runID, CreateTeamTaskInput{
			TaskID:      taskID,
			Subject:     subject,
			Description: description,
			DependsOn:   dependsOn,
		})
		if task != nil {
			return jsonString(task), nil
		}
		return "Task was not created. Check the subject, dependencies and team status.", nil
	},
}

func stringArg(args map[string]any, key string) string {
	value, ok := args[key]
	if !ok || value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

// TaskCreateTool 导出 TaskCreate 工具。
var TaskCreateTool = taskCreateTool

// taskListTool 是 TaskList 工具定义。
var taskListTool = &Tool{
	Name:          TASK_LIST_TOOL_META.Name,
	DisplayName:   TASK_LIST_TOOL_META.DisplayName,
	Description:   TASK_LIST_TOOL_META.Description,
	Readonly:      TASK_LIST_TOOL_META.Readonly,
	IsBuiltIn:     TASK_LIST_TOOL_META.IsBuiltIn,
	Interruptible: ToolInterruptibilityNever,
	Parameters:    TASK_LIST_TOOL_META.Parameters,
	Run: func(args map[string]any, runContext *ToolRunContext) (ToolRunResult, error) {
		runID := activeTeam()
		if runID == "" {
			return noTeam(), nil
		}
		var tasks []TeamTask
		if ListTeamTasksHook != nil {
			tasks = ListTeamTasksHook(runID)
		}
		if tasks == nil {
			tasks = []TeamTask{}
		}
		return jsonString(tasks), nil
	},
}

// TaskListTool 导出 TaskList 工具。
var TaskListTool = taskListTool

// taskGetTool 是 TaskGet 工具定义。
var taskGetTool = &Tool{
	Name:          TASK_GET_TOOL_META.Name,
	DisplayName:   TASK_GET_TOOL_META.DisplayName,
	Description:   TASK_GET_TOOL_META.Description,
	Readonly:      TASK_GET_TOOL_META.Readonly,
	IsBuiltIn:     TASK_GET_TOOL_META.IsBuiltIn,
	Interruptible: ToolInterruptibilityNever,
	Parameters:    TASK_GET_TOOL_META.Parameters,
	Run: func(args map[string]any, runContext *ToolRunContext) (ToolRunResult, error) {
		runID := activeTeam()
		if runID == "" {
			return noTeam(), nil
		}
		taskID, _ := args["task_id"].(string)
		var task *TeamTask
		if GetTeamTaskHook != nil {
			task = GetTeamTaskHook(runID, taskID)
		}
		if task != nil {
			return jsonString(task), nil
		}
		return fmt.Sprintf("Task not found: %s", taskID), nil
	},
}

// TaskGetTool 导出 TaskGet 工具。
var TaskGetTool = taskGetTool

// taskUpdateTool 是 TaskUpdate 工具定义。
var taskUpdateTool = &Tool{
	Name:          TASK_UPDATE_TOOL_META.Name,
	DisplayName:   TASK_UPDATE_TOOL_META.DisplayName,
	Description:   TASK_UPDATE_TOOL_META.Description,
	Readonly:      TASK_UPDATE_TOOL_META.Readonly,
	IsBuiltIn:     TASK_UPDATE_TOOL_META.IsBuiltIn,
	Interruptible: ToolInterruptibilityNever,
	Parameters:    TASK_UPDATE_TOOL_META.Parameters,
	Run: func(args map[string]any, runContext *ToolRunContext) (ToolRunResult, error) {
		runID := activeTeam()
		if runID == "" {
			return noTeam(), nil
		}
		taskID, _ := args["task_id"].(string)
		status, _ := args["status"].(string)
		member := currentDispatchAgentType()
		var existing *TeamTask
		if GetTeamTaskHook != nil {
			existing = GetTeamTaskHook(runID, taskID)
		}
		if existing == nil {
			return fmt.Sprintf("Task not found: %s", taskID), nil
		}
		if status == "in_progress" {
			owner := member
			if owner == "" {
				if rawOwner, ok := args["owner"].(string); ok {
					owner = strings.TrimSpace(rawOwner)
				}
			}
			if owner == "" {
				return "A task claim needs an owner.", nil
			}
			if existing.Owner != "" && existing.Owner != owner {
				return fmt.Sprintf("Task is already owned by %s.", existing.Owner), nil
			}
			if existing.Blocked {
				return "Task is blocked by incomplete dependencies.", nil
			}
			var task *TeamTask
			if ClaimTeamTaskHook != nil {
				task = ClaimTeamTaskHook(runID, taskID, owner)
			}
			if task != nil {
				return jsonString(task), nil
			}
			return "Task cannot be claimed. It may be blocked, completed or already owned.", nil
		}
		if status == "completed" {
			if member != "" && existing.Owner != "" && existing.Owner != member {
				return fmt.Sprintf("Task is owned by %s, not %s.", existing.Owner, member), nil
			}
			if existing.Blocked {
				return "Task is blocked by incomplete dependencies.", nil
			}
			owner := member
			if member == "" {
				if rawOwner, ok := args["owner"].(string); ok {
					owner = strings.TrimSpace(rawOwner)
				}
			}
			var hook HookEventResult
			if FireTaskCompletedHook != nil {
				if result, err := FireTaskCompletedHook(existing.TaskID, existing.Subject, existing.Description, owner, runContextSignal(runContext)); err == nil {
					hook = result
				}
			}
			if hook.Blocked {
				reason := hook.BlockReason
				if reason == "" {
					reason = "A task hook refused it."
				}
				return "Task completion blocked: " + reason, nil
			}
			var task *TeamTask
			if CompleteTeamTaskHook != nil {
				task = CompleteTeamTaskHook(runID, taskID, owner)
			}
			if task != nil {
				return jsonString(task), nil
			}
			return "Task cannot be completed.", nil
		}
		return "TaskUpdate status must be in_progress or completed.", nil
	},
}

// TaskUpdateTool 导出 TaskUpdate 工具。
var TaskUpdateTool = taskUpdateTool
