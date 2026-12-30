// DAP 协议类型：客户端读写的最小线协议子集与会话展示类型。
//
// 来源：core/dap/types.ts
package dap

import "encoding/json"

// DapRequestMessage 是客户端/适配器发出的请求消息。
type DapRequestMessage struct {
	Seq       int             `json:"seq"`
	Type      string          `json:"type"`
	Command   string          `json:"command"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// DapResponseMessage 是对请求的响应。
type DapResponseMessage struct {
	Seq        int             `json:"seq"`
	Type       string          `json:"type"`
	RequestSeq int             `json:"request_seq"`
	Success    bool            `json:"success"`
	Command    string          `json:"command"`
	Message    string          `json:"message,omitempty"`
	Body       json.RawMessage `json:"body,omitempty"`
}

// DapEventMessage 是适配器主动推送的事件。
type DapEventMessage struct {
	Seq   int             `json:"seq"`
	Type  string          `json:"type"`
	Event string          `json:"event"`
	Body  json.RawMessage `json:"body,omitempty"`
}

// DapCapabilities 是 initialize 响应里用到的能力字段。
type DapCapabilities struct {
	SupportsConfigurationDoneRequest *bool                          `json:"supportsConfigurationDoneRequest,omitempty"`
	SupportsTerminateRequest         *bool                          `json:"supportsTerminateRequest,omitempty"`
	SupportsRestartRequest           *bool                          `json:"supportsRestartRequest,omitempty"`
	SupportsConditionalBreakpoints   *bool                          `json:"supportsConditionalBreakpoints,omitempty"`
	SupportsEvaluateForHovers        *bool                          `json:"supportsEvaluateForHovers,omitempty"`
	SupportsSetVariable              *bool                          `json:"supportsSetVariable,omitempty"`
	SupportsExceptionInfoRequest     *bool                          `json:"supportsExceptionInfoRequest,omitempty"`
	ExceptionBreakpointFilters       []DapExceptionBreakpointFilter `json:"exceptionBreakpointFilters,omitempty"`
}

// DapExceptionBreakpointFilter 是异常断点过滤器。
type DapExceptionBreakpointFilter struct {
	Filter string `json:"filter"`
	Label  string `json:"label"`
}

// DapSource 是源码位置。
type DapSource struct {
	Name            string `json:"name,omitempty"`
	Path            string `json:"path,omitempty"`
	SourceReference *int   `json:"sourceReference,omitempty"`
}

// DapThread 是调试线程。
type DapThread struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// DapStackFrame 是栈帧。
type DapStackFrame struct {
	ID     int        `json:"id"`
	Name   string     `json:"name"`
	Source *DapSource `json:"source,omitempty"`
	Line   int        `json:"line"`
	Column int        `json:"column"`
}

// DapScope 是作用域。
type DapScope struct {
	Name               string `json:"name"`
	VariablesReference int    `json:"variablesReference"`
	Expensive          *bool  `json:"expensive,omitempty"`
	PresentationHint   string `json:"presentationHint,omitempty"`
}

// DapVariable 是变量。
type DapVariable struct {
	Name               string `json:"name"`
	Value              string `json:"value"`
	Type               string `json:"type,omitempty"`
	VariablesReference int    `json:"variablesReference"`
	EvaluateName       string `json:"evaluateName,omitempty"`
	NamedVariables     *int   `json:"namedVariables,omitempty"`
}

// DapBreakpoint 是适配器返回的断点状态。
type DapBreakpoint struct {
	ID       *int       `json:"id,omitempty"`
	Verified bool       `json:"verified"`
	Line     *int       `json:"line,omitempty"`
	Source   *DapSource `json:"source,omitempty"`
	Message  string     `json:"message,omitempty"`
}

// DapStoppedEventBody 是 stopped 事件体。
type DapStoppedEventBody struct {
	Reason            string `json:"reason"`
	Description       string `json:"description,omitempty"`
	ThreadID          *int   `json:"threadId,omitempty"`
	AllThreadsStopped *bool  `json:"allThreadsStopped,omitempty"`
	Text              string `json:"text,omitempty"`
}

// DapOutputEventBody 是 output 事件体。
type DapOutputEventBody struct {
	Category string `json:"category,omitempty"`
	Output   string `json:"output,omitempty"`
}

// DapExitedEventBody 是 exited 事件体。
type DapExitedEventBody struct {
	ExitCode *int `json:"exitCode,omitempty"`
}

// DapEvaluateResponse 是 evaluate 响应体。
type DapEvaluateResponse struct {
	Result             string `json:"result"`
	Type               string `json:"type,omitempty"`
	VariablesReference *int   `json:"variablesReference,omitempty"`
}

// DebugBreakpoint 是 TNT 自己跟踪的断点，独立于适配器 id。
type DebugBreakpoint struct {
	File      string `json:"file"`
	Line      int    `json:"line"`
	Condition string `json:"condition,omitempty"`
	Verified  bool   `json:"verified"`
	Message   string `json:"message,omitempty"`
}

// DebugSessionStatus 是调试会话状态。
type DebugSessionStatus = string

// DebugLocation 是当前暂停位置。
type DebugLocation struct {
	File         string `json:"file,omitempty"`
	Line         *int   `json:"line,omitempty"`
	Column       *int   `json:"column,omitempty"`
	FunctionName string `json:"functionName,omitempty"`
}

// DebugSessionSummary 是会话摘要。
type DebugSessionSummary struct {
	ID          string             `json:"id"`
	Adapter     string             `json:"adapter"`
	Status      DebugSessionStatus `json:"status"`
	Cwd         string             `json:"cwd"`
	Program     string             `json:"program,omitempty"`
	StopReason  string             `json:"stopReason,omitempty"`
	Location    *DebugLocation     `json:"location,omitempty"`
	ExitCode    *int               `json:"exitCode,omitempty"`
	Breakpoints []DebugBreakpoint  `json:"breakpoints"`
	StartedAt   int64              `json:"startedAt"`
	OutputBytes int                `json:"outputBytes"`
}

// DebugRunState 是运行结果状态。
type DebugRunState = string

// DebugRunOutcome 是一次运行/单步后的结果。
type DebugRunOutcome struct {
	State    DebugRunState       `json:"state"`
	TimedOut bool                `json:"timedOut"`
	Summary  DebugSessionSummary `json:"summary"`
}
