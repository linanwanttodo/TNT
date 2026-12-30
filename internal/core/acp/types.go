// ACP（Agent Client Protocol）壳层类型：GUI 契约与 TNT 使用的线上协议子集。
// AcpWire* 字段形状对齐 @agentclientprotocol/sdk v1 schema；SDK 与本文冲突时以 SDK 为准。
// 来源：core/acp/types.ts
package acp

// AcpConfigOptionValue 是 select 选项的一个值。
type AcpConfigOptionValue struct {
	Value       string  `json:"value"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
}

// AcpConfigOptionEntry 是 select 选项条目：扁平值与分组共用。
type AcpConfigOptionEntry struct {
	Value       string                 `json:"value,omitempty"`
	Name        string                 `json:"name,omitempty"`
	Description *string                `json:"description,omitempty"`
	Group       string                 `json:"group,omitempty"`
	Options     []AcpConfigOptionValue `json:"options,omitempty"`
}

// AcpConfigOption 是 agent 配置项（select 或 boolean）。
type AcpConfigOption struct {
	Type         string                 `json:"type"`
	ID           string                 `json:"id"`
	Name         string                 `json:"name"`
	Category     *string                `json:"category"`
	Description  *string                `json:"description"`
	CurrentValue any                    `json:"currentValue"`
	Options      []AcpConfigOptionEntry `json:"options,omitempty"`
}

// AcpKernelInfo 是内核视图。注意 env 有意不在此类型中（可能含密钥）。
type AcpKernelInfo struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Kind        string   `json:"kind"` // native | bundled | external
	Command     string   `json:"command,omitempty"`
	InstallHint string   `json:"installHint,omitempty"`
	Source      string   `json:"source,omitempty"`
	Args        []string `json:"args,omitempty"`
	Enabled     bool     `json:"enabled"`
	Installed   bool     `json:"installed"`
	Builtin     bool     `json:"builtin"`
}

// AcpMode 是 agent 模式。
type AcpMode struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
}

// AcpModes 是当前模式与可用模式集合。
type AcpModes struct {
	CurrentModeID  string    `json:"currentModeId"`
	AvailableModes []AcpMode `json:"availableModes"`
}

// AcpSessionState 是外部 ACP 会话的 GUI 状态。
type AcpSessionState struct {
	KernelID      string            `json:"kernelId"`
	ConfigOptions []AcpConfigOption `json:"configOptions"`
	Modes         *AcpModes         `json:"modes"`
	AgentName     string            `json:"agentName,omitempty"`
}

// ---------------------------------------------------------------------------
// ACP 线上协议类型（@agentclientprotocol/sdk v1 子集）
// ---------------------------------------------------------------------------

// AcpWireContentBlock 是内容块联合（展平表示）。
type AcpWireContentBlock struct {
	Type        string           `json:"type"`
	Text        string           `json:"text,omitempty"`
	Data        string           `json:"data,omitempty"`
	MimeType    *string          `json:"mimeType,omitempty"`
	URI         string           `json:"uri,omitempty"`
	Name        string           `json:"name,omitempty"`
	Title       *string          `json:"title,omitempty"`
	Description *string          `json:"description,omitempty"`
	Size        *int64           `json:"size,omitempty"`
	Resource    *AcpWireResource `json:"resource,omitempty"`
}

// AcpWireResource 是嵌入资源（文本或 blob）。
type AcpWireResource struct {
	URI      string  `json:"uri"`
	Text     string  `json:"text,omitempty"`
	Blob     string  `json:"blob,omitempty"`
	MimeType *string `json:"mimeType,omitempty"`
}

// AcpWireToolCallContent 是工具调用内容块联合（展平表示）。
type AcpWireToolCallContent struct {
	Type       string               `json:"type"` // content | diff | terminal
	Content    *AcpWireContentBlock `json:"content,omitempty"`
	Path       string               `json:"path,omitempty"`
	OldText    *string              `json:"oldText,omitempty"`
	NewText    string               `json:"newText,omitempty"`
	TerminalID string               `json:"terminalId,omitempty"`
}

// AcpWireToolCallStatus 是工具调用状态。
type AcpWireToolCallStatus = string

const (
	AcpWireToolCallStatusPending    AcpWireToolCallStatus = "pending"
	AcpWireToolCallStatusInProgress AcpWireToolCallStatus = "in_progress"
	AcpWireToolCallStatusCompleted  AcpWireToolCallStatus = "completed"
	AcpWireToolCallStatusFailed     AcpWireToolCallStatus = "failed"
)

// AcpWirePermissionOptionKind 是权限选项种类。
type AcpWirePermissionOptionKind = string

const (
	AcpWirePermissionOptionAllowOnce    AcpWirePermissionOptionKind = "allow_once"
	AcpWirePermissionOptionAllowAlways  AcpWirePermissionOptionKind = "allow_always"
	AcpWirePermissionOptionRejectOnce   AcpWirePermissionOptionKind = "reject_once"
	AcpWirePermissionOptionRejectAlways AcpWirePermissionOptionKind = "reject_always"
)

// AcpWirePermissionOption 是 agent 提供的权限选项。
type AcpWirePermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

// AcpWireToolCall 是权限请求里的工具调用描述。
type AcpWireToolCall struct {
	ToolCallID string                   `json:"toolCallId"`
	Title      *string                  `json:"title,omitempty"`
	Name       *string                  `json:"name,omitempty"`
	Kind       *string                  `json:"kind,omitempty"`
	Status     *string                  `json:"status,omitempty"`
	RawInput   any                      `json:"rawInput,omitempty"`
	Content    []AcpWireToolCallContent `json:"content,omitempty"`
	Locations  []any                    `json:"locations,omitempty"`
}

// AcpWireRequestPermissionParams 是 session/request_permission 的参数。
type AcpWireRequestPermissionParams struct {
	SessionID string                    `json:"sessionId"`
	ToolCall  AcpWireToolCall           `json:"toolCall"`
	Options   []AcpWirePermissionOption `json:"options"`
}

// AcpWireRequestPermissionOutcome 是权限请求结果分支。
type AcpWireRequestPermissionOutcome struct {
	Outcome  string `json:"outcome"` // cancelled | selected
	OptionID string `json:"optionId,omitempty"`
}

// AcpWireRequestPermissionResult 是 session/request_permission 的响应。
type AcpWireRequestPermissionResult struct {
	Outcome AcpWireRequestPermissionOutcome `json:"outcome"`
}

// AcpWireSessionUpdate 是 session/update 通知的 update 载荷（映射前）。
type AcpWireSessionUpdate map[string]any
