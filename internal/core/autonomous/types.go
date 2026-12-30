// 自主目标（autonomous goals）的数据类型：用户设定的方向，由本地心跳唤醒反复推进。
// 存储层刻意与宿主无关：CLI、IDE 宿主和定时任务运行器共用同一批文件与规则。
//
// 来源：core/autonomous/types.ts
package autonomous

import "fmt"

// AutonomousGoalStatus 是目标的生命周期状态。
type AutonomousGoalStatus string

const (
	GoalStatusQueued  AutonomousGoalStatus = "queued"
	GoalStatusActive  AutonomousGoalStatus = "active"
	GoalStatusPaused  AutonomousGoalStatus = "paused"
	GoalStatusBlocked AutonomousGoalStatus = "blocked"
	GoalStatusDone    AutonomousGoalStatus = "done"
	GoalStatusDropped AutonomousGoalStatus = "dropped"
)

// AutonomousGoalSource 是目标来源。
type AutonomousGoalSource string

const (
	GoalSourceUser          AutonomousGoalSource = "user"
	GoalSourceAgentProposed AutonomousGoalSource = "agent-proposed"
)

// AutonomousGoalBudget 是目标的硬预算上限；nil 字段表示不限制。
type AutonomousGoalBudget struct {
	MaxTokens      *float64 `json:"maxTokens,omitempty"`
	MaxCostUsd     *float64 `json:"maxCostUsd,omitempty"`
	MaxWallMinutes *float64 `json:"maxWallMinutes,omitempty"`
	// MaxRuns 是心跳运行次数上限，包含第一次。
	MaxRuns *float64 `json:"maxRuns,omitempty"`
}

// AutonomousGoalSpent 是目标已消耗的预算。
type AutonomousGoalSpent struct {
	Tokens    float64 `json:"tokens"`
	CostUsd   float64 `json:"costUsd"`
	Runs      int     `json:"runs"`
	StartedAt *string `json:"startedAt,omitempty"`
}

// AutonomousGoal 是一个自主目标。
type AutonomousGoal struct {
	ID       string               `json:"id"`
	Title    string               `json:"title"`
	Detail   string               `json:"detail"`
	Source   AutonomousGoalSource `json:"source"`
	Status   AutonomousGoalStatus `json:"status"`
	Priority float64              `json:"priority"`
	// Workspace 是该目标可以修改的工作区/仓库根目录。
	Workspace string               `json:"workspace"`
	Budget    AutonomousGoalBudget `json:"budget"`
	Spent     AutonomousGoalSpent  `json:"spent"`
	NextRunAt *string              `json:"nextRunAt,omitempty"`
	// LastReportAt 是最近一次报告时间。
	LastReportAt *string  `json:"lastReportAt,omitempty"`
	Blockers     []string `json:"blockers"`
	// ParentId 是活动用户目标内由 agent 提议的子目标所属的方向。
	ParentId *string `json:"parentId,omitempty"`
	// RequiresConfirmation 为 true 时表示活动方向之外的 agent 提议需要用户确认；
	// 用户目标与方向内的子目标不需要。
	RequiresConfirmation bool `json:"requiresConfirmation"`
	// RunningSince 在心跳运行进行中设置；结束时或恢复时清除。
	RunningSince *string `json:"runningSince,omitempty"`
	// ConsecutiveFailures / ConsecutiveNoProgress 是连续失败与无进展计数（停滞保护）。
	ConsecutiveFailures   int    `json:"consecutiveFailures"`
	ConsecutiveNoProgress int    `json:"consecutiveNoProgress"`
	CreatedAt             string `json:"createdAt"`
	UpdatedAt             string `json:"updatedAt"`
}

// AutonomousReport 是一次心跳运行的结构化报告。
type AutonomousReportSpent struct {
	Tokens  *float64 `json:"tokens,omitempty"`
	CostUsd *float64 `json:"costUsd,omitempty"`
}

type AutonomousReport struct {
	GoalID string `json:"goalId"`
	At     string `json:"at"`
	// Summary 用一两句话说明这次运行做了什么。
	Summary string `json:"summary"`
	// Evidence 是支撑总结的命令/测试/CI/提交；为空表示没有证据。
	Evidence []string `json:"evidence"`
	// Progress 表示经过验证的进展，而不只是活动。
	Progress    bool                   `json:"progress"`
	Spent       *AutonomousReportSpent `json:"spent,omitempty"`
	NextStep    *string                `json:"nextStep,omitempty"`
	Blockers    []string               `json:"blockers,omitempty"`
	Interrupted *bool                  `json:"interrupted,omitempty"`
}

// AddAutonomousGoalInput 是新增目标的输入。
type AddAutonomousGoalInput struct {
	Title     string
	Detail    string
	Source    *AutonomousGoalSource
	Priority  *float64
	Workspace string
	Budget    *AutonomousGoalBudget
	ParentID  *string
	// Status 只对直接的用户目标生效；agent 提议总是以 queued 开始。
	Status *string
}

// RedirectAutonomousGoalInput 是重定向目标的补丁。
type RedirectAutonomousGoalInput struct {
	Title     *string
	Detail    *string
	Priority  *float64
	Budget    *AutonomousGoalBudget
	NextRunAt *string
}

// RecordReportInput 是记录一次心跳结果的输入。
type RecordReportInput struct {
	Summary  string
	Evidence []string
	Progress bool
	Tokens   *float64
	CostUsd  *float64
	NextStep *string
	Blockers []string
	Failed   *bool
}

// AutonomousGoalError 是带分类码的自主目标错误。
type AutonomousGoalError struct {
	Code    string
	Message string
}

func (e *AutonomousGoalError) Error() string { return e.Message }

func newGoalError(code, message string) *AutonomousGoalError {
	return &AutonomousGoalError{Code: code, Message: message}
}

func (e *AutonomousGoalError) String() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}
