// Webview 与 IDE 宿主之间的 Workflow 消息类型（纯类型模块）。
// 来源：core/protocol/workflow.ts
package protocol

// WorkflowRunSummaryStatus 是一次运行的总结状态。
type WorkflowRunSummaryStatus = string

// WorkflowRunSummary 是运行摘要（时间戳为毫秒）。
type WorkflowRunSummary struct {
	RunID         string           `json:"runId"`
	Name          string           `json:"name,omitempty"`
	Status        string           `json:"status"`
	StartedAt     int64            `json:"startedAt"`
	FinishedAt    *int64           `json:"finishedAt,omitempty"`
	AgentsStarted int              `json:"agentsStarted"`
	Phases        []string         `json:"phases"`
	Usage         WorkflowRunUsage `json:"usage"`
	ResultPreview string           `json:"resultPreview,omitempty"`
	Error         string           `json:"error,omitempty"`
}

// WorkflowRunUsage 是运行消耗。
type WorkflowRunUsage struct {
	PromptTokens     int     `json:"promptTokens"`
	CompletionTokens int     `json:"completionTokens"`
	CostUSD          float64 `json:"costUsd"`
}

// SavedWorkflowInfo 是已保存工作流的元信息。
type SavedWorkflowInfo struct {
	Name        string   `json:"name"`
	Scope       string   `json:"scope"` // project | global
	FilePath    string   `json:"filePath"`
	Description string   `json:"description,omitempty"`
	Phases      []string `json:"phases,omitempty"`
}

// WorkflowListResponse 是 workflow/list 的响应。
type WorkflowListResponse struct {
	Runs  []WorkflowRunSummary `json:"runs"`
	Saved []SavedWorkflowInfo  `json:"saved"`
}

// WorkflowStartRequest 是 workflow/start 的请求。
type WorkflowStartRequest struct {
	Script     string `json:"script,omitempty"`
	SavedName  string `json:"savedName,omitempty"`
	SavedScope string `json:"savedScope,omitempty"`
	Args       any    `json:"args,omitempty"`
	Task       string `json:"task,omitempty"`
}

// WorkflowSavedManageAction 是保存项管理动作。
type WorkflowSavedManageAction = string

// WorkflowSavedManageRequest 是 workflow/savedManage 的请求。
type WorkflowSavedManageRequest struct {
	Action    string `json:"action"`
	Name      string `json:"name"`
	Scope     string `json:"scope"`
	Script    string `json:"script,omitempty"`
	Overwrite *bool  `json:"overwrite,omitempty"`
}

// WorkflowSavedManageResponse 是 workflow/savedManage 的响应。
type WorkflowSavedManageResponse struct {
	Saved  []SavedWorkflowInfo `json:"saved"`
	Script string              `json:"script,omitempty"`
}

// WorkflowHostEvent 是宿主推给 webview 的时间线事件。
// shortcut: WorkflowEvent 来自 workflow/types（其它批次），此处用 any 保留其透传形态；
// 仅 confirm_requested / run_summary 两个本文件声明的分支有具体字段。
type WorkflowHostEvent struct {
	Type    string              `json:"type"`
	Plan    map[string]any      `json:"plan,omitempty"`
	Summary *WorkflowRunSummary `json:"summary,omitempty"`
}

// WorkflowEventPush 是 workflow/event 的消息体。
type WorkflowEventPush struct {
	RunID string            `json:"runId"`
	Event WorkflowHostEvent `json:"event"`
}
