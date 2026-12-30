// Hooks 系统的类型定义：事件名、settings.json 里的处理器配置、
// 传给 hook 的事件输入 JSON、hook 返回的输出 JSON 与聚合结果。
// 协议形状与外部 agent hook 设置格式保持兼容。
//
// 来源：core/hooks/types.ts
package hooks

import (
	"encoding/json"
	"strings"
)

// HookEventName 是 hook 事件名。
type HookEventName string

// HookEventNames 是全部受支持的事件名（顺序与 TS 一致）。
var HookEventNames = []HookEventName{
	"PreToolUse",
	"PostToolUse",
	"PostToolUseFailure",
	"PermissionRequest",
	"UserPromptSubmit",
	"SessionStart",
	"SessionEnd",
	"Stop",
	"Notification",
	"SubagentStart",
	"SubagentStop",
	"TaskCreated",
	"TaskCompleted",
	"TeammateIdle",
	"PreCompact",
	"ConfigChange",
	"WorktreeCreate",
	"WorktreeRemove",
}

// HookHandler 是 settings.json 里一个 hook 处理器的配置。
// TS 里是四种处理器联合类型；这里用单一结构承载 JSON 配置，字段与各类型一致。
type HookHandler struct {
	// Enabled 为 false 时不运行但保留声明；省略视为启用。
	Enabled       *bool             `json:"enabled,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	StatusMessage string            `json:"statusMessage,omitempty"`
	Type          string            `json:"type"`
	// Command 处理器字段。
	Command string `json:"command,omitempty"`
	// HTTP 处理器字段。
	URL string `json:"url,omitempty"`
	// Prompt / Agent 处理器字段；$ARGUMENTS 会被替换为输入 JSON。
	Prompt         string   `json:"prompt,omitempty"`
	Model          string   `json:"model,omitempty"`
	AllowedEnvVars []string `json:"allowedEnvVars,omitempty"`
	// Timeout 是超时秒数：command 默认 600，http/prompt 30，agent 60。
	Timeout float64 `json:"timeout,omitempty"`
	// Once 表示每个进程只运行一次，之后该事件不再运行它。
	Once  bool `json:"once,omitempty"`
	Async bool `json:"async,omitempty"`
}

func (h HookHandler) isEnabled() bool {
	return h.Enabled == nil || *h.Enabled
}

// HookMatcherGroup 是一个 matcher 组：正则过滤 + 一个或多个处理器。
type HookMatcherGroup struct {
	// Matcher 为空、"" 或 "*" 表示匹配全部。
	Matcher string        `json:"matcher,omitempty"`
	Hooks   []HookHandler `json:"hooks"`
}

// HooksConfig 是 settings.json 里的 hooks 对象：事件名到 matcher 组的映射。
type HooksConfig map[string][]HookMatcherGroup

// HookSettingsFile 是设置文件里与 hooks 有关的部分。
type HookSettingsFile struct {
	Hooks           HooksConfig `json:"hooks,omitempty"`
	Description     string      `json:"description,omitempty"`
	DisableAllHooks bool        `json:"disableAllHooks,omitempty"`
	DisabledHooks   []string    `json:"disabledHooks,omitempty"`
}

// HookInputBase 是每个事件输入都有的公共字段。
type HookInputBase struct {
	SessionID      string `json:"session_id"`
	TranscriptPath string `json:"transcript_path"`
	Cwd            string `json:"cwd"`
	PermissionMode string `json:"permission_mode,omitempty"`
}

// HookInput 是所有事件输入的公共接口。
type HookInput interface {
	EventName() string
	Base() *HookInputBase
}

// PreToolUseInput 是 PreToolUse 事件输入。
type PreToolUseInput struct {
	HookInputBase
	HookEventName string `json:"hook_event_name"`
	ToolName      string `json:"tool_name"`
	ToolInput     any    `json:"tool_input"`
	ToolUseID     string `json:"tool_use_id"`
}

func (i PreToolUseInput) EventName() string { return "PreToolUse" }
func (i PreToolUseInput) Base() *HookInputBase {
	return &i.HookInputBase
}

// PostToolUseInput 是 PostToolUse 事件输入。
type PostToolUseInput struct {
	HookInputBase
	HookEventName string `json:"hook_event_name"`
	ToolName      string `json:"tool_name"`
	ToolInput     any    `json:"tool_input"`
	ToolResponse  any    `json:"tool_response"`
	ToolUseID     string `json:"tool_use_id"`
}

func (i PostToolUseInput) EventName() string { return "PostToolUse" }
func (i PostToolUseInput) Base() *HookInputBase {
	return &i.HookInputBase
}

// PostToolUseFailureInput 是 PostToolUseFailure 事件输入。
type PostToolUseFailureInput struct {
	HookInputBase
	HookEventName string `json:"hook_event_name"`
	ToolName      string `json:"tool_name"`
	ToolInput     any    `json:"tool_input"`
	ToolUseID     string `json:"tool_use_id"`
	Error         string `json:"error"`
	IsInterrupt   *bool  `json:"is_interrupt,omitempty"`
}

func (i PostToolUseFailureInput) EventName() string { return "PostToolUseFailure" }
func (i PostToolUseFailureInput) Base() *HookInputBase {
	return &i.HookInputBase
}

// PermissionRequestInput 是 PermissionRequest 事件输入。
type PermissionRequestInput struct {
	HookInputBase
	HookEventName string `json:"hook_event_name"`
	ToolName      string `json:"tool_name"`
	ToolInput     any    `json:"tool_input"`
}

func (i PermissionRequestInput) EventName() string { return "PermissionRequest" }
func (i PermissionRequestInput) Base() *HookInputBase {
	return &i.HookInputBase
}

// UserPromptSubmitInput 是 UserPromptSubmit 事件输入。
type UserPromptSubmitInput struct {
	HookInputBase
	HookEventName string `json:"hook_event_name"`
	Prompt        string `json:"prompt"`
}

func (i UserPromptSubmitInput) EventName() string { return "UserPromptSubmit" }
func (i UserPromptSubmitInput) Base() *HookInputBase {
	return &i.HookInputBase
}

// SessionStartSource 是会话启动来源。
type SessionStartSource string

const (
	SessionStartSourceStartup SessionStartSource = "startup"
	SessionStartSourceResume  SessionStartSource = "resume"
	SessionStartSourceClear   SessionStartSource = "clear"
	SessionStartSourceCompact SessionStartSource = "compact"
)

// SessionStartInput 是 SessionStart 事件输入。
type SessionStartInput struct {
	HookInputBase
	HookEventName string             `json:"hook_event_name"`
	Source        SessionStartSource `json:"source"`
	AgentType     string             `json:"agent_type,omitempty"`
	Model         string             `json:"model,omitempty"`
}

func (i SessionStartInput) EventName() string { return "SessionStart" }
func (i SessionStartInput) Base() *HookInputBase {
	return &i.HookInputBase
}

// SessionEndReason 是会话结束原因。
type SessionEndReason string

const (
	SessionEndReasonClear                     SessionEndReason = "clear"
	SessionEndReasonLogout                    SessionEndReason = "logout"
	SessionEndReasonPromptInputExit           SessionEndReason = "prompt_input_exit"
	SessionEndReasonOther                     SessionEndReason = "other"
	SessionEndReasonBypassPermissionsDisabled SessionEndReason = "bypass_permissions_disabled"
)

// SessionEndInput 是 SessionEnd 事件输入。
type SessionEndInput struct {
	HookInputBase
	HookEventName string           `json:"hook_event_name"`
	Reason        SessionEndReason `json:"reason"`
}

func (i SessionEndInput) EventName() string { return "SessionEnd" }
func (i SessionEndInput) Base() *HookInputBase {
	return &i.HookInputBase
}

// StopInput 是 Stop 事件输入。
type StopInput struct {
	HookInputBase
	HookEventName        string `json:"hook_event_name"`
	StopHookActive       bool   `json:"stop_hook_active"`
	LastAssistantMessage string `json:"last_assistant_message,omitempty"`
}

func (i StopInput) EventName() string { return "Stop" }
func (i StopInput) Base() *HookInputBase {
	return &i.HookInputBase
}

// NotificationInput 是 Notification 事件输入。
type NotificationInput struct {
	HookInputBase
	HookEventName    string `json:"hook_event_name"`
	Message          string `json:"message"`
	Title            string `json:"title,omitempty"`
	NotificationType string `json:"notification_type"`
}

func (i NotificationInput) EventName() string { return "Notification" }
func (i NotificationInput) Base() *HookInputBase {
	return &i.HookInputBase
}

// SubagentStartInput 是 SubagentStart 事件输入。
type SubagentStartInput struct {
	HookInputBase
	HookEventName string `json:"hook_event_name"`
	AgentID       string `json:"agent_id"`
	AgentType     string `json:"agent_type"`
}

func (i SubagentStartInput) EventName() string { return "SubagentStart" }
func (i SubagentStartInput) Base() *HookInputBase {
	return &i.HookInputBase
}

// SubagentStopInput 是 SubagentStop 事件输入。
type SubagentStopInput struct {
	HookInputBase
	HookEventName        string `json:"hook_event_name"`
	StopHookActive       bool   `json:"stop_hook_active"`
	AgentID              string `json:"agent_id"`
	AgentTranscriptPath  string `json:"agent_transcript_path"`
	AgentType            string `json:"agent_type"`
	LastAssistantMessage string `json:"last_assistant_message,omitempty"`
}

func (i SubagentStopInput) EventName() string { return "SubagentStop" }
func (i SubagentStopInput) Base() *HookInputBase {
	return &i.HookInputBase
}

// TaskCreatedInput 是 TaskCreated 事件输入。
type TaskCreatedInput struct {
	HookInputBase
	HookEventName   string `json:"hook_event_name"`
	TaskID          string `json:"task_id"`
	TaskSubject     string `json:"task_subject"`
	TaskDescription string `json:"task_description,omitempty"`
	TeammateName    string `json:"teammate_name,omitempty"`
	TeamName        string `json:"team_name,omitempty"`
}

func (i TaskCreatedInput) EventName() string { return "TaskCreated" }
func (i TaskCreatedInput) Base() *HookInputBase {
	return &i.HookInputBase
}

// TaskCompletedInput 是 TaskCompleted 事件输入。
type TaskCompletedInput struct {
	HookInputBase
	HookEventName   string `json:"hook_event_name"`
	TaskID          string `json:"task_id"`
	TaskSubject     string `json:"task_subject"`
	TaskDescription string `json:"task_description,omitempty"`
	TeammateName    string `json:"teammate_name,omitempty"`
	TeamName        string `json:"team_name,omitempty"`
}

func (i TaskCompletedInput) EventName() string { return "TaskCompleted" }
func (i TaskCompletedInput) Base() *HookInputBase {
	return &i.HookInputBase
}

// TeammateIdleInput 是 TeammateIdle 事件输入。
type TeammateIdleInput struct {
	HookInputBase
	HookEventName        string `json:"hook_event_name"`
	TeammateName         string `json:"teammate_name"`
	TeamName             string `json:"team_name,omitempty"`
	LastAssistantMessage string `json:"last_assistant_message,omitempty"`
}

func (i TeammateIdleInput) EventName() string { return "TeammateIdle" }
func (i TeammateIdleInput) Base() *HookInputBase {
	return &i.HookInputBase
}

// PreCompactInput 是 PreCompact 事件输入。
type PreCompactInput struct {
	HookInputBase
	HookEventName      string  `json:"hook_event_name"`
	Trigger            string  `json:"trigger"`
	CustomInstructions *string `json:"custom_instructions"`
}

func (i PreCompactInput) EventName() string { return "PreCompact" }
func (i PreCompactInput) Base() *HookInputBase {
	return &i.HookInputBase
}

// ConfigChangeInput 是 ConfigChange 事件输入。
type ConfigChangeInput struct {
	HookInputBase
	HookEventName string `json:"hook_event_name"`
	Source        string `json:"source"`
	FilePath      string `json:"file_path,omitempty"`
}

func (i ConfigChangeInput) EventName() string { return "ConfigChange" }
func (i ConfigChangeInput) Base() *HookInputBase {
	return &i.HookInputBase
}

// WorktreeCreateInput 是 WorktreeCreate 事件输入。
type WorktreeCreateInput struct {
	HookInputBase
	HookEventName string `json:"hook_event_name"`
	Name          string `json:"name"`
}

func (i WorktreeCreateInput) EventName() string { return "WorktreeCreate" }
func (i WorktreeCreateInput) Base() *HookInputBase {
	return &i.HookInputBase
}

// WorktreeRemoveInput 是 WorktreeRemove 事件输入。
type WorktreeRemoveInput struct {
	HookInputBase
	HookEventName string `json:"hook_event_name"`
	WorktreePath  string `json:"worktree_path"`
}

func (i WorktreeRemoveInput) EventName() string { return "WorktreeRemove" }
func (i WorktreeRemoveInput) Base() *HookInputBase {
	return &i.HookInputBase
}

// PermissionRequestDecision 是 PermissionRequest hook 的决策对象。
type PermissionRequestDecision struct {
	Behavior     string         `json:"behavior"`
	UpdatedInput map[string]any `json:"updatedInput,omitempty"`
	Message      string         `json:"message,omitempty"`
	Interrupt    bool           `json:"interrupt,omitempty"`
}

// HookSpecificOutput 是各事件特定的输出字段联合。
type HookSpecificOutput struct {
	HookEventName            string          `json:"hookEventName,omitempty"`
	PermissionDecision       string          `json:"permissionDecision,omitempty"`
	PermissionDecisionReason string          `json:"permissionDecisionReason,omitempty"`
	UpdatedInput             map[string]any  `json:"updatedInput,omitempty"`
	AdditionalContext        string          `json:"additionalContext,omitempty"`
	UpdatedMCPToolOutput     any             `json:"updatedMCPToolOutput,omitempty"`
	Decision                 json.RawMessage `json:"decision,omitempty"`
}

// HookOutput 是 hook 返回的完整 JSON 输出 schema。
type HookOutput struct {
	Continue           *bool               `json:"continue,omitempty"`
	SuppressOutput     *bool               `json:"suppressOutput,omitempty"`
	StopReason         string              `json:"stopReason,omitempty"`
	Decision           string              `json:"decision,omitempty"`
	SystemMessage      string              `json:"systemMessage,omitempty"`
	Reason             string              `json:"reason,omitempty"`
	AdditionalContext  string              `json:"additionalContext,omitempty"`
	HookSpecificOutput *HookSpecificOutput `json:"hookSpecificOutput,omitempty"`
}

// UnmarshalJSON 宽松解析：hook 输出来自外部进程，字段类型不符时忽略该字段而不是整份丢弃。
func (o *HookOutput) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*o = HookOutput{}
	for key, value := range raw {
		switch key {
		case "continue":
			var b bool
			if json.Unmarshal(value, &b) == nil {
				o.Continue = &b
			}
		case "suppressOutput":
			var b bool
			if json.Unmarshal(value, &b) == nil {
				o.SuppressOutput = &b
			}
		case "stopReason":
			_ = json.Unmarshal(value, &o.StopReason)
		case "decision":
			_ = json.Unmarshal(value, &o.Decision)
		case "systemMessage":
			_ = json.Unmarshal(value, &o.SystemMessage)
		case "reason":
			_ = json.Unmarshal(value, &o.Reason)
		case "additionalContext":
			_ = json.Unmarshal(value, &o.AdditionalContext)
		case "hookSpecificOutput":
			var specific HookSpecificOutput
			if json.Unmarshal(value, &specific) == nil {
				o.HookSpecificOutput = &specific
			}
		}
	}
	return nil
}

// UnmarshalJSON 宽松解析 hookSpecificOutput：保持事件名与 decision 原始形态，供聚合阶段校验。
func (s *HookSpecificOutput) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*s = HookSpecificOutput{}
	if value, ok := raw["hookEventName"]; ok {
		_ = json.Unmarshal(value, &s.HookEventName)
	}
	if value, ok := raw["permissionDecision"]; ok {
		_ = json.Unmarshal(value, &s.PermissionDecision)
	}
	if value, ok := raw["permissionDecisionReason"]; ok {
		_ = json.Unmarshal(value, &s.PermissionDecisionReason)
	}
	if value, ok := raw["updatedInput"]; ok {
		var updated map[string]any
		if json.Unmarshal(value, &updated) == nil {
			s.UpdatedInput = updated
		}
	}
	if value, ok := raw["additionalContext"]; ok {
		_ = json.Unmarshal(value, &s.AdditionalContext)
	}
	if value, ok := raw["updatedMCPToolOutput"]; ok && strings.TrimSpace(string(value)) != "null" {
		var updated any
		if json.Unmarshal(value, &updated) == nil {
			s.UpdatedMCPToolOutput = updated
		}
	}
	if value, ok := raw["decision"]; ok {
		s.Decision = value
	}
	return nil
}

// HookExecutionResult 是单个 hook 的执行结果。
type HookExecutionResult struct {
	Output *HookOutput
	Stdout string
	Stderr string
	// ExitCode 只对 command 类有意义。
	ExitCode int
	// Blocked 表示 hook 阻止了动作（exit 2 或 decision:"block"）。
	Blocked bool
	// BlockReason 是阻止原因（stderr 或 output.reason）。
	BlockReason string
	// HookSource 是产生该结果的 hook 标识，便于诊断。
	HookSource string
}

// HookEventResult 是某个事件所有匹配 hook 的聚合结果。
type HookEventResult struct {
	Blocked                   bool
	BlockReason               string
	AdditionalContext         string
	PermissionDecision        string
	PermissionDecisionReason  string
	UpdatedInput              map[string]any
	PermissionRequestDecision *PermissionRequestDecision
	// UpdatedMCPToolOutput 只对 mcp__ 前缀工具生效。
	UpdatedMCPToolOutput any
	Results              []HookExecutionResult
}

// MatcherFieldMap 声明每个事件用输入的哪个字段匹配 matcher 正则。
var MatcherFieldMap = map[HookEventName]string{
	"PreToolUse":         "tool_name",
	"PostToolUse":        "tool_name",
	"PostToolUseFailure": "tool_name",
	"PermissionRequest":  "tool_name",
	"SessionStart":       "source",
	"SessionEnd":         "reason",
	"Notification":       "notification_type",
	"SubagentStart":      "agent_type",
	"SubagentStop":       "agent_type",
	"PreCompact":         "trigger",
	"ConfigChange":       "source",
}

// NoMatcherEvents 是不支持 matcher 的事件（每次都触发）。
var NoMatcherEvents = []HookEventName{
	"UserPromptSubmit",
	"Stop",
	"WorktreeCreate",
	"WorktreeRemove",
}
