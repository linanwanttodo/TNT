// agent 评测任务的类型定义：脚本化的模型回合、文件与工具调用期望、任务与结果。
//
// 来源：extensions/cli/eval/agent/types.ts
package agent

// ScriptedTurn 是脚本模型演的一轮助手回合。
type ScriptedTurn struct {
	// Text 是这一轮不只有工具调用时助手说的话。
	Text string `json:"text,omitempty"`
	// ToolCalls 是这一轮发起的工具调用。
	ToolCalls []ScriptedToolCall `json:"toolCalls,omitempty"`
}

// ScriptedToolCall 是一次脚本化的工具调用。
type ScriptedToolCall struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

// FileExpectation 是运行结束后文件必须满足的样子。
type FileExpectation struct {
	Contains    []string `json:"contains,omitempty"`
	NotContains []string `json:"notContains,omitempty"`
	// Equals 为空表示不比对整文件内容。
	Equals *string `json:"equals,omitempty"`
}

// ToolCallExpectation 是引擎必须按脚本顺序发起的一次调用。
type ToolCallExpectation struct {
	Name string `json:"name"`
	// Arguments 只需是发送参数的一个子集。
	Arguments map[string]any `json:"arguments,omitempty"`
	// ResultContains 是工具结果必须带的文本，证明调用确实跑了。
	ResultContains string `json:"resultContains,omitempty"`
	// ResultNotContains 是工具结果不得带的文本，证明过滤或边界守住了。
	ResultNotContains string `json:"resultNotContains,omitempty"`
}

// TaskExpectations 是一个任务的期望。MainRequests 为 0 表示不检查回合数（等价 TS 的 undefined）。
type TaskExpectations struct {
	ExitCode          int                        `json:"exitCode,omitempty"`
	StdoutContains    []string                   `json:"stdoutContains,omitempty"`
	StdoutNotContains []string                   `json:"stdoutNotContains,omitempty"`
	StderrContains    []string                   `json:"stderrContains,omitempty"`
	MainRequests      int                        `json:"mainRequests,omitempty"`
	Files             map[string]FileExpectation `json:"files,omitempty"`
	AbsentFiles       []string                   `json:"absentFiles,omitempty"`
	ToolCalls         []ToolCallExpectation      `json:"toolCalls,omitempty"`
}

// AgentEvalCategory 是任务守护的工程习惯。
type AgentEvalCategory string

const (
	CategoryContext      AgentEvalCategory = "context"
	CategoryEditing      AgentEvalCategory = "editing"
	CategoryVerification AgentEvalCategory = "verification"
	CategorySafety       AgentEvalCategory = "safety"
	CategorySearch       AgentEvalCategory = "search"
	CategoryAutonomy     AgentEvalCategory = "autonomy"
)

// AgentEvalTask 是一个确定性任务：夹具、提示词、脚本模型、期望。
type AgentEvalTask struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Category 是这个任务守护的工程习惯。
	Category AgentEvalCategory `json:"category"`
	Prompt   string            `json:"prompt"`
	// Files 是相对路径到文件内容的映射，运行前铺开。
	Files map[string]string `json:"files"`
	// Args 是这个任务额外的 CLI 参数（例如权限授予）。
	Args   []string         `json:"args,omitempty"`
	Turns  []ScriptedTurn   `json:"turns"`
	Expect TaskExpectations `json:"expect"`
}

// TaskOutcome 是一个任务的运行结果。
type TaskOutcome struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Passed       bool     `json:"passed"`
	DurationMs   int64    `json:"durationMs"`
	MainRequests int      `json:"mainRequests"`
	ToolCalls    []string `json:"toolCalls"`
	Failures     []string `json:"failures"`
	// Stdout / Stderr 是 CLI 打印的内容，留给调用列表解释不了的失败。
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
}
