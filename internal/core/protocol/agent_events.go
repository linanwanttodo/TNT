// Package protocol 定义 core 与各表面（webview/IDE）之间的协议类型与事件词汇。
// 本文件是引擎输出事件词汇：表面只渲染这些事件，不接触引擎内部。
// 来源：core/protocol/agentEvents.ts
package protocol

import (
	"sync"
	"time"
)

// ToolStatusName 是工具调用在事件流里的状态名。
type ToolStatusName string

const (
	ToolStatusGenerated  ToolStatusName = "generated"
	ToolStatusGenerating ToolStatusName = "generating"
	ToolStatusCalling    ToolStatusName = "calling"
	ToolStatusDone       ToolStatusName = "done"
	ToolStatusErrored    ToolStatusName = "errored"
	ToolStatusCanceled   ToolStatusName = "canceled"
)

// AgentEventType 是 AgentEvent 的 type 判别值。
type AgentEventType = string

// AgentQuizQuestion 是一道 AskQuestion 问题。
type AgentQuizQuestion struct {
	Question      string   `json:"question"`
	Options       []string `json:"options,omitempty"`
	DefaultAnswer *string  `json:"defaultAnswer,omitempty"`
	MultiSelect   *bool    `json:"multiSelect,omitempty"`
	FreeText      *bool    `json:"freeText,omitempty"`
	Header        *string  `json:"header,omitempty"`
}

// AgentQuizItemAnswer 是单题答案，按请求顺序排列。
type AgentQuizItemAnswer struct {
	Question       string   `json:"question"`
	Answer         string   `json:"answer"`
	IsCustomAnswer bool     `json:"isCustomAnswer"`
	Selected       []string `json:"selected,omitempty"`
}

// AgentEditEvent 是编辑器内编辑生命周期（ACP tool call 的 _meta.tnt.edit）。
type AgentEditEvent struct {
	EditID   string  `json:"editId"`
	Path     string  `json:"path"`
	Phase    string  `json:"phase"` // begin | segment | end
	Seq      *int    `json:"seq,omitempty"`
	OldText  *string `json:"oldText,omitempty"`
	NewText  string  `json:"newText,omitempty"`
	ToolName string  `json:"toolName,omitempty"`
}

// AgentPermissionOption 是外部 agent 自带的权限选项。
type AgentPermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

// TurnTotals 是整轮总量台账。
type TurnTotals struct {
	InputTokens     int     `json:"inputTokens"`
	OutputTokens    int     `json:"outputTokens"`
	CacheReadTokens int     `json:"cacheReadTokens"`
	Cost            float64 `json:"cost"`
	Rounds          int     `json:"rounds"`
}

// AgentEventInput 是盖上投递信封（sessionId/turnId/seq/timestamp）前的事件负载。
// TS 的可辨识联合在 Go 里展平为带 Type 判别字段的结构体，未知分支字段由 omitempty 隐藏。
// shortcut: 联合展平后不阻止跨分支字段同时出现，校验交给产生方；JSON 字段名与 TS 一致。
type AgentEventInput struct {
	Type string `json:"type"`

	// turn.started / model.changed / workspace.changed
	Model         string  `json:"model,omitempty"`
	HistoryLength *int    `json:"historyLength,omitempty"`
	UserInput     *string `json:"userInput,omitempty"`
	Path          string  `json:"path,omitempty"`
	Branch        *string `json:"branch,omitempty"`

	// content.delta / reasoning.delta
	Delta string `json:"delta,omitempty"`

	// tool.started / tool.updated / tool.finished
	ToolCallID       string          `json:"toolCallId,omitempty"`
	ToolName         string          `json:"toolName,omitempty"`
	Args             any             `json:"args,omitempty"`
	ParentToolCallID string          `json:"parentToolCallId,omitempty"`
	Edit             *AgentEditEvent `json:"edit,omitempty"`
	Status           ToolStatusName  `json:"status,omitempty"`
	Result           string          `json:"result,omitempty"`

	// permission.requested / permission.resolved
	RequestID         string                  `json:"requestId,omitempty"`
	ToolArgs          any                     `json:"toolArgs,omitempty"`
	Preview           any                     `json:"preview,omitempty"`
	EscalationReason  *string                 `json:"escalationReason,omitempty"`
	ToolTitle         *string                 `json:"toolTitle,omitempty"`
	ToolKind          *string                 `json:"toolKind,omitempty"`
	Locations         []any                   `json:"locations,omitempty"`
	PermissionOptions []AgentPermissionOption `json:"permissionOptions,omitempty"`
	Approved          *bool                   `json:"approved,omitempty"`
	Decision          *string                 `json:"decision,omitempty"`
	TimedOut          *bool                   `json:"timedOut,omitempty"`
	Aborted           *bool                   `json:"aborted,omitempty"`

	// question.requested / question.answered
	Question      string              `json:"question,omitempty"`
	Options       []string            `json:"options,omitempty"`
	DefaultAnswer *string             `json:"defaultAnswer,omitempty"`
	Questions     []AgentQuizQuestion `json:"questions,omitempty"`

	// notice / turn.failed
	Message string `json:"message,omitempty"`

	// compaction.finished
	ReductionRatio *float64 `json:"reductionRatio,omitempty"`

	// turn.completed / turn.interrupted
	Content    *string     `json:"content,omitempty"`
	Usage      any         `json:"usage,omitempty"`
	TurnTotals *TurnTotals `json:"turnTotals,omitempty"`
	Reason     string      `json:"reason,omitempty"`
	Notice     *string     `json:"notice,omitempty"`

	// queue.changed
	Length *int `json:"length,omitempty"`

	// session.changed
	ChangedSessionID string `json:"sessionId,omitempty"`

	// subagent.*
	AgentName      string `json:"agentName,omitempty"`
	Prompt         string `json:"prompt,omitempty"`
	ChildSessionID string `json:"childSessionId,omitempty"`
	Success        *bool  `json:"success,omitempty"`
	Cancelled      *bool  `json:"cancelled,omitempty"`
	Verdict        string `json:"verdict,omitempty"`

	// team.brief
	TeamRunID string `json:"teamRunId,omitempty"`
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
	BriefType string `json:"briefType,omitempty"`
}

// AgentEvent 是带投递信封的引擎事件。
type AgentEvent struct {
	SessionID string `json:"sessionId"`
	TurnID    string `json:"turnId"`
	Seq       int    `json:"seq"`
	Timestamp int64  `json:"timestamp"`
	AgentEventInput
}

// EventSequence 为事件盖上会话、轮次身份与递增序号，同一轮内事件全序。
type EventSequence struct {
	sessionID string
	turnID    string
	now       func() int64
	seq       int
}

// CreateEventSequence 创建事件序号生成器；now 为空时使用毫秒时间戳。
func CreateEventSequence(sessionID, turnID string, now func() int64) *EventSequence {
	if now == nil {
		now = func() int64 { return time.Now().UnixMilli() }
	}
	return &EventSequence{sessionID: sessionID, turnID: turnID, now: now}
}

// Next 给出一条已编号事件。
func (s *EventSequence) Next(event AgentEventInput) AgentEvent {
	s.seq++
	return AgentEvent{
		SessionID:       s.sessionID,
		TurnID:          s.turnID,
		Seq:             s.seq,
		Timestamp:       s.now(),
		AgentEventInput: event,
	}
}

// LastSeq 返回最近一次分配的序号。
func (s *EventSequence) LastSeq() int { return s.seq }

// EventGate 丢弃表面已经越过的旧事件，保留每个 turn 的水位。
type EventGate struct {
	mu   sync.Mutex
	seen map[string]int
}

// Accept 报告事件是否应被接受并推进水位。
func (g *EventGate) Accept(event AgentEvent) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.seen == nil {
		g.seen = make(map[string]int)
	}
	last := g.seen[event.TurnID]
	if event.Seq <= last {
		return false
	}
	g.seen[event.TurnID] = event.Seq
	return true
}
