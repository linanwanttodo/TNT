// 协议包出口：命令词汇 + 引擎事件词汇（事件序号、防重闸门与进程级事件总线）。
// TS 版这里只是 `export * from "./commands.js"` 与 `export * from
// "core/protocol/agentEvents.js"` 的重导出。
//
// 来源：extensions/cli/src/protocol/index.ts
package protocol

import (
	"sort"
	"sync"
	"time"
)

// AgentEvent 是引擎的输出事件（TS 联合类型的扁平 Go 表示）。
// 字段与 TS 载荷一一对应，JSON tag 保持协议名。
type AgentEvent struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionId"`
	TurnID    string `json:"turnId"`
	Seq       int64  `json:"seq"`
	Timestamp int64  `json:"timestamp"`

	// content.delta / reasoning.delta
	Delta string `json:"delta,omitempty"`
	// turn.started
	Model         string `json:"model,omitempty"`
	HistoryLength int    `json:"historyLength,omitempty"`
	UserInput     string `json:"userInput,omitempty"`
	// tool.*
	ToolCallID       string `json:"toolCallId,omitempty"`
	ToolName         string `json:"toolName,omitempty"`
	Args             any    `json:"args,omitempty"`
	Status           string `json:"status,omitempty"`
	Result           string `json:"result,omitempty"`
	ParentToolCallID string `json:"parentToolCallId,omitempty"`
	// permission.*
	RequestID        string `json:"requestId,omitempty"`
	Approved         *bool  `json:"approved,omitempty"`
	Decision         string `json:"decision,omitempty"`
	TimedOut         bool   `json:"timedOut,omitempty"`
	Aborted          bool   `json:"aborted,omitempty"`
	EscalationReason string `json:"escalationReason,omitempty"`
	// question.*
	Question string `json:"question,omitempty"`
	// notice
	Message string `json:"message,omitempty"`
	// compaction.finished
	ReductionRatio *float64 `json:"reductionRatio,omitempty"`
	// turn.completed / turn.interrupted / turn.failed
	Content    *string              `json:"content,omitempty"`
	TurnTotals *TurnUsageProjection `json:"turnTotals,omitempty"`
	Notice     string               `json:"notice,omitempty"`
	Reason     string               `json:"reason,omitempty"`
	// queue.changed
	Length int `json:"length,omitempty"`
	// session.changed / model.changed / workspace.changed
	Path   string `json:"path,omitempty"`
	Branch string `json:"branch,omitempty"`
}

// TurnUsageProjection 是一次回合的账目投影。
type TurnUsageProjection struct {
	InputTokens     int     `json:"inputTokens"`
	OutputTokens    int     `json:"outputTokens"`
	CacheReadTokens int     `json:"cacheReadTokens"`
	Cost            float64 `json:"cost"`
	Rounds          int     `json:"rounds"`
}

// EventSequence 为同一回合的事件盖上回合身份与单调递增的 seq。
type EventSequence struct {
	sessionID string
	turnID    string
	now       func() int64
	seq       int64
}

// CreateEventSequence 创建事件序号器。
func CreateEventSequence(sessionID, turnID string, now func() int64) *EventSequence {
	if now == nil {
		now = func() int64 { return time.Now().UnixMilli() }
	}
	return &EventSequence{sessionID: sessionID, turnID: turnID, now: now}
}

// Next 盖上信封字段并返回新事件。
func (s *EventSequence) Next(event AgentEvent) AgentEvent {
	s.seq++
	event.SessionID = s.sessionID
	event.TurnID = s.turnID
	event.Seq = s.seq
	event.Timestamp = s.now()
	return event
}

// LastSeq 返回最近分配的序号。
func (s *EventSequence) LastSeq() int64 { return s.seq }

// EventGate 丢弃界面已经越过的迟到事件，并保留每个回合的水位。
type EventGate struct {
	mu   sync.Mutex
	seen map[string]int64
}

// NewEventGate 创建闸门。
func NewEventGate() *EventGate {
	return &EventGate{seen: map[string]int64{}}
}

// Accept 报告事件是否应被接收。
func (g *EventGate) Accept(event AgentEvent) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.seen == nil {
		g.seen = map[string]int64{}
	}
	last := g.seen[event.TurnID]
	if event.Seq <= last {
		return false
	}
	g.seen[event.TurnID] = event.Seq
	return true
}

// 进程级事件总线：面向非调用方的界面（例如 SSE 端点）扇出事件。
type agentEventBus struct {
	mu        sync.Mutex
	nextID    int
	listeners map[int]func(AgentEvent)
	sessions  map[int]string
}

var eventBus = &agentEventBus{listeners: map[int]func(AgentEvent){}, sessions: map[int]string{}}

// PublishAgentEvent 向所有订阅者发布事件。
func PublishAgentEvent(event AgentEvent) {
	eventBus.mu.Lock()
	type entry struct {
		id       int
		listener func(AgentEvent)
	}
	entries := make([]entry, 0, len(eventBus.listeners))
	for id, listener := range eventBus.listeners {
		entries = append(entries, entry{id, listener})
	}
	eventBus.mu.Unlock()
	sort.Slice(entries, func(i, j int) bool { return entries[i].id < entries[j].id })
	for _, e := range entries {
		e.listener(event)
	}
}

// SubscribeAgentEvents 订阅事件；传入 sessionID 时仅接收该会话的事件。
// 返回的函数用于取消订阅。
func SubscribeAgentEvents(listener func(AgentEvent), sessionID ...string) func() {
	scope := ""
	if len(sessionID) > 0 {
		scope = sessionID[0]
	}
	eventBus.mu.Lock()
	eventBus.nextID++
	id := eventBus.nextID
	eventBus.sessions[id] = scope
	eventBus.listeners[id] = func(event AgentEvent) {
		if scope == "" || event.SessionID == scope {
			listener(event)
		}
	}
	eventBus.mu.Unlock()
	return func() {
		eventBus.mu.Lock()
		delete(eventBus.listeners, id)
		delete(eventBus.sessions, id)
		eventBus.mu.Unlock()
	}
}

// ResetAgentEventBus 清空全部订阅者（测试用）。
func ResetAgentEventBus() {
	eventBus.mu.Lock()
	eventBus.listeners = map[int]func(AgentEvent){}
	eventBus.sessions = map[int]string{}
	eventBus.mu.Unlock()
}
