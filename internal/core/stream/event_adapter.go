// 把引擎的回调面翻译成事件协议：回调是引擎的接缝，本适配器是唯一知道
// 每个回调对应哪个事件的地方，界面因此可以订阅协议而引擎无需引入协议包。
//
// 来源：core/stream/eventAdapter.ts
package stream

import (
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
)

// AgentEventStreamOptions 是事件流构造参数。
type AgentEventStreamOptions struct {
	SessionID string
	TurnID    string
	// Emit 是消费者的出口，控制器在此发布。
	Emit func(event map[string]any)
	// Now 是时间戳来源（毫秒），nil 时用系统时钟。
	Now func() int64
}

// AgentEventStream 是按 turn 递增序号发布事件的对象。
type AgentEventStream struct {
	sessionID string
	turnID    string
	emit      func(event map[string]any)
	now       func() int64
	mu        sync.Mutex
	seq       int
}

// CreateAgentEventStream 创建事件流：每个事件盖上 sessionId/turnId/seq/timestamp。
func CreateAgentEventStream(options AgentEventStreamOptions) *AgentEventStream {
	now := options.Now
	if now == nil {
		now = nowMs
	}
	emit := options.Emit
	if emit == nil {
		emit = func(map[string]any) {}
	}
	return &AgentEventStream{
		sessionID: options.SessionID,
		turnID:    options.TurnID,
		emit:      emit,
		now:       now,
	}
}

// Publish 盖戳并发布一个事件，返回带上序号与时间的事件。
func (s *AgentEventStream) Publish(event map[string]any) map[string]any {
	s.mu.Lock()
	s.seq++
	seq := s.seq
	s.mu.Unlock()
	stamped := make(map[string]any, len(event)+4)
	for key, value := range event {
		stamped[key] = value
	}
	stamped["sessionId"] = s.sessionID
	stamped["turnId"] = s.turnID
	stamped["seq"] = seq
	stamped["timestamp"] = s.now()
	s.emit(stamped)
	return stamped
}

// LastSeq 返回已发布的最大序号。
func (s *AgentEventStream) LastSeq() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seq
}

// Callbacks 把内层回调包装成同时发布协议事件的回调面。
func (s *AgentEventStream) Callbacks(inner *StreamCallbacks) *StreamCallbacks {
	callbacks := &StreamCallbacks{}
	if inner != nil {
		*callbacks = *inner
	}
	callbacks.OnContent = func(content string) {
		s.Publish(map[string]any{"type": "content.delta", "delta": content})
		if inner != nil && inner.OnContent != nil {
			inner.OnContent(content)
		}
	}
	callbacks.OnReasoning = func(delta string) {
		s.Publish(map[string]any{"type": "reasoning.delta", "delta": delta})
		if inner != nil && inner.OnReasoning != nil {
			inner.OnReasoning(delta)
		}
	}
	callbacks.OnToolStart = func(toolName string, toolArgs any, toolCallID string) {
		s.Publish(map[string]any{
			"type":       "tool.started",
			"toolName":   toolName,
			"args":       toolArgs,
			"toolCallId": toolCallID,
		})
		if inner != nil && inner.OnToolStart != nil {
			inner.OnToolStart(toolName, toolArgs, toolCallID)
		}
	}
	callbacks.OnToolUpdate = func(update ToolStatusUpdate) {
		s.Publish(map[string]any{
			"type":       "tool.updated",
			"toolCallId": update.ToolCallID,
			"toolName":   update.ToolName,
			"status":     update.Status,
		})
		if inner != nil && inner.OnToolUpdate != nil {
			inner.OnToolUpdate(update)
		}
	}
	callbacks.OnToolResult = func(result, toolName string, status string, toolCallID string, toolArgs any) {
		s.Publish(map[string]any{
			"type":       "tool.finished",
			"args":       toolArgs,
			"toolName":   toolName,
			"status":     status,
			"result":     result,
			"toolCallId": toolCallID,
		})
		if inner != nil && inner.OnToolResult != nil {
			inner.OnToolResult(result, toolName, status, toolCallID, toolArgs)
		}
	}
	callbacks.OnToolError = func(errText string, toolName string) {
		publishedName := toolName
		if publishedName == "" {
			publishedName = "unknown"
		}
		s.Publish(map[string]any{
			"type":     "tool.finished",
			"toolName": publishedName,
			"status":   "errored",
			"result":   errText,
		})
		if inner != nil && inner.OnToolError != nil {
			inner.OnToolError(errText, toolName)
		}
	}
	callbacks.OnToolPermissionRequest = func(
		toolName string,
		toolArgs any,
		requestID string,
		preview []core.PermissionPreview,
		details *ToolPermissionRequestDetails,
	) {
		event := map[string]any{
			"type":      "permission.requested",
			"requestId": requestID,
			"toolName":  toolName,
			"toolArgs":  toolArgs,
			"preview":   preview,
		}
		if details != nil {
			event["toolCallId"] = details.ToolCallID
			event["escalationReason"] = details.EscalationReason
		}
		s.Publish(event)
		if inner != nil && inner.OnToolPermissionRequest != nil {
			inner.OnToolPermissionRequest(toolName, toolArgs, requestID, preview, details)
		}
	}
	callbacks.OnToolPermissionResolved = func(requestID string, result ToolPermissionResolution) {
		s.Publish(map[string]any{
			"type":      "permission.resolved",
			"requestId": requestID,
			"approved":  result.Approved,
			"decision":  result.Decision,
			"timedOut":  result.TimedOut,
			"aborted":   result.Aborted,
		})
		if inner != nil && inner.OnToolPermissionResolved != nil {
			inner.OnToolPermissionResolved(requestID, result)
		}
	}
	callbacks.OnSystemMessage = func(message string) {
		s.Publish(map[string]any{"type": "notice", "message": message})
		if inner != nil && inner.OnSystemMessage != nil {
			inner.OnSystemMessage(message)
		}
	}
	return callbacks
}
