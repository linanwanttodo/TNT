// 动态 workflow 运行时：沙箱化编排脚本与宿主（CLI / GUI / 独立代理窗口）
// 之间的公开契约。
//
// 脚本是一段纯 async 函数体。它只能访问注入的全局 `agent / parallel /
// pipeline / phase / log / args / budget`；所有副作用都经宿主提供的
// WorkflowDispatch，也就是宿主的子代理执行器与权限引擎。脚本本身不具备
// fs / 网络 / shell 能力。
//
// 运行时层面不可能嵌套 workflow：沙箱内没有 workflow API。宿主还必须从每个
// 子代理的工具集里移除 Workflow 工具，避免被派发的代理再起一个 workflow；
// 深度靠脚本结构（parallel / pipeline）表达，而不是递归。
//
// 来源：core/workflow/types.ts
package workflow

// WorkflowMeta 是脚本可导出的 `export const meta = {...}` 静态声明。
type WorkflowMeta struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Phases 是脚本打算经过的阶段标题，用于确认卡片 / 时间线。
	Phases []string `json:"phases,omitempty"`
}

// WorkflowAgentRequest 是脚本内一次 agent() 派发请求。
type WorkflowAgentRequest struct {
	Prompt    string `json:"prompt"`
	AgentType string `json:"agentType,omitempty"`
	Model     string `json:"model,omitempty"`
	Label     string `json:"label,omitempty"`
	// Phase 是 agent() 调用时捕获的阶段（或 opts.phase 覆盖）。
	Phase string `json:"phase,omitempty"`
	// Schema 是结果必须满足的 JSON Schema 子集，见 schema.go。
	Schema    any    `json:"schema,omitempty"`
	Isolation string `json:"isolation,omitempty"`
	// Attempt 从 1 开始的尝试序号；重试时递增。
	Attempt int `json:"attempt"`
}

// WorkflowAgentUsage 是 agent 用量（与运行合计同形，见 runtime.go）。
type WorkflowAgentUsage = UsageTotals

// WorkflowToolCallInfo 是宿主报告的被派发代理的一次工具调用。
type WorkflowToolCallInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// WorkflowAgentProgress 是宿主在代理运行中可上报的实时进度：所有字段可选，
// 只在宿主确实知道时出现——运行时不发明模型、工具调用、输出或会话。
// 这里刻意没有实时 usage：宿主在代理落定前都不知道 token 数。
type WorkflowAgentProgress struct {
	SessionID       string                `json:"sessionId,omitempty"`
	SessionOpenable bool                  `json:"sessionOpenable,omitempty"`
	Model           string                `json:"model,omitempty"`
	ToolCall        *WorkflowToolCallInfo `json:"toolCall,omitempty"`
	OutputDelta     string                `json:"outputDelta,omitempty"`
}

type WorkflowProgressReporter func(progress WorkflowAgentProgress)

// WorkflowAgentOutcome 是宿主一次尝试的返回。
type WorkflowAgentOutcome struct {
	Text string `json:"text"`
	// Structured 是预解析的结构化结果，优先于把 text 当 JSON 解析。
	Structured      any                    `json:"structured,omitempty"`
	SessionID       string                 `json:"sessionId,omitempty"`
	SessionOpenable bool                   `json:"sessionOpenable,omitempty"`
	Model           string                 `json:"model,omitempty"`
	ToolCalls       []WorkflowToolCallInfo `json:"toolCalls,omitempty"`
	Usage           *WorkflowAgentUsage    `json:"usage,omitempty"`
}

// WorkflowDispatch 是宿主端口：把一个子代理跑到结束。signal 在运行被取消或
// 预算到达上限时关闭，宿主应尽快停掉子代理。返回错误把该次尝试标记为失败
// （脚本要求 retries 时可重试）；错误可以携带 usage / sessionId /
// sessionOpenable / model / toolCalls（见 WorkflowDispatchError），运行时按
// 与成功一致的方式记账。report 是实时进度通道，可选，落定后的上报被丢弃。
type WorkflowDispatch func(req WorkflowAgentRequest, signal <-chan struct{}, report WorkflowProgressReporter) (WorkflowAgentOutcome, error)

// WorkflowDispatchError 对应 TS 中挂在 rejection 上的附加字段的错误。
type WorkflowDispatchError struct {
	Message         string
	Name            string
	Usage           *WorkflowAgentUsage
	SessionID       string
	SessionOpenable bool
	Model           string
	ToolCalls       []WorkflowToolCallInfo
}

func (e *WorkflowDispatchError) Error() string { return e.Message }

// ErrorName 对应 JS 错误的 name。
func (e *WorkflowDispatchError) ErrorName() string {
	if e.Name != "" {
		return e.Name
	}
	return "Error"
}

type WorkflowLimits struct {
	// Concurrency 是最大并发派发数，默认 8。
	Concurrency int
	// MaxAgents 是每次运行接受的 agent() 调用上限，默认 200。
	MaxAgents int
	// BudgetUsd 是美元上限；累计成本到达后中止在飞的代理，之后的 agent()
	// 抛预算错误。
	BudgetUsd *float64
	// BudgetTokens 是 token 上限（prompt + completion），语义同上。
	BudgetTokens *int
}

// WorkflowRunStatus 是一次运行的终态。
type WorkflowRunStatus string

const (
	RunStatusCompleted WorkflowRunStatus = "completed"
	RunStatusCancelled WorkflowRunStatus = "cancelled"
	RunStatusFailed    WorkflowRunStatus = "failed"
	RunStatusRejected  WorkflowRunStatus = "rejected"
)

// 事件类型常量（对应 TS 的 WorkflowEvent 联合类型判别字段）。
const (
	EventRunStarted    = "run_started"
	EventPhase         = "phase"
	EventLog           = "log"
	EventAgentStarted  = "agent_started"
	EventAgentProgress = "agent_progress"
	EventAgentFinished = "agent_finished"
	EventAgentFailed   = "agent_failed"
	EventRunFinished   = "run_finished"
)

// WorkflowEvent 是时间线事件。所有事件都会投递给 onEvent 并写入 ledger
// （写入时附带 runId），包括 run_started / run_finished。
type WorkflowEvent struct {
	Type string `json:"type"`
	// RunID 只在写入 ledger 时存在。
	RunID           string                 `json:"runId,omitempty"`
	Meta            *WorkflowMeta          `json:"meta,omitempty"`
	Title           string                 `json:"title,omitempty"`
	Message         string                 `json:"message,omitempty"`
	ID              string                 `json:"id,omitempty"`
	Label           string                 `json:"label,omitempty"`
	Phase           string                 `json:"phase,omitempty"`
	AgentType       string                 `json:"agentType,omitempty"`
	Model           string                 `json:"model,omitempty"`
	SessionID       string                 `json:"sessionId,omitempty"`
	SessionOpenable bool                   `json:"sessionOpenable,omitempty"`
	ToolCall        *WorkflowToolCallInfo  `json:"toolCall,omitempty"`
	ToolCalls       []WorkflowToolCallInfo `json:"toolCalls,omitempty"`
	OutputDelta     string                 `json:"outputDelta,omitempty"`
	Usage           *WorkflowAgentUsage    `json:"usage,omitempty"`
	Error           string                 `json:"error,omitempty"`
	Status          string                 `json:"status,omitempty"`
	Timestamp       int64                  `json:"timestamp"`
}

// WorkflowPlan 是运行开始前宿主确认卡片上展示的内容。
type WorkflowPlan struct {
	Meta         *WorkflowMeta `json:"meta,omitempty"`
	Concurrency  int           `json:"concurrency"`
	MaxAgents    int           `json:"maxAgents"`
	BudgetUsd    *float64      `json:"budgetUsd,omitempty"`
	BudgetTokens *int          `json:"budgetTokens,omitempty"`
	// ScriptPreview 是截断后的脚本源码。
	ScriptPreview string `json:"scriptPreview"`
}

// WorkflowLedger 是只追加的事件落盘端口（见 NewJSONLLedger）。
type WorkflowLedger interface {
	Append(event WorkflowEvent)
}

// RunWorkflowOptions 是 runWorkflow 的入参。
type RunWorkflowOptions struct {
	// Script 是 async 函数体；可用顶层 await / return 与
	// `export const meta = {...}`（执行前被剥掉）。
	Script string
	// Args 是暴露给脚本 args 全局的 JSON 可序列化值。
	Args any
	// Meta 覆盖脚本里解析出的 meta。
	Meta   *WorkflowMeta
	Limits *WorkflowLimits
	// Signal 关闭时取消运行：在飞派发被中止、排队代理永不到达、脚本 worker
	// 被硬终止（同步死循环也一样），状态变为 cancelled。
	Signal <-chan struct{}
	// SyncTimeoutMs 是脚本阻塞 worker 线程不舍让（同步循环）的最长时间，
	// 超过硬终止。默认 30s；await agent() 的等待不计入。
	SyncTimeoutMs int
	// WallTimeoutMs 是脚本执行的整墙钟上限（可选）。
	WallTimeoutMs int
	Dispatch      WorkflowDispatch
	OnEvent       func(e WorkflowEvent)
	Ledger        WorkflowLedger
	// Confirm 是确认闸门：提供时会在任何派发前收到 plan；返回 false 则拒绝
	// 运行（状态 rejected，零派发）。省略时立即开始。
	Confirm func(plan WorkflowPlan) (bool, error)
	RunID   string
}

// WorkflowRunResult 是一次运行的终态记录。
type WorkflowRunResult struct {
	RunID  string            `json:"runId"`
	Status WorkflowRunStatus `json:"status"`
	// Result 是脚本返回值（JSON 可序列化），只在 completed 时有。
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
	// AgentsStarted 是真正开始派发的 agent() 调用数（重试只计一次）。
	AgentsStarted int         `json:"agentsStarted"`
	Usage         UsageTotals `json:"usage"`
	Phases        []string    `json:"phases"`
	Logs          []string    `json:"logs"`
}

// WorkflowAgentOptions 是脚本内 agent(prompt, opts) 的选项。
type WorkflowAgentOptions struct {
	AgentType string
	Model     string
	Label     string
	Phase     string
	Schema    any
	Isolation string
	// Retries 重试失败尝试（派发错误或 schema 不匹配），默认 0，最大 3。
	Retries int
}
