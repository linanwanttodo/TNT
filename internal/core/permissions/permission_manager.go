// 权限提示注册表：请求由界面通过批准/拒绝回答；超时与中止各只结算一次并广播事件。
//
// 来源：core/permissions/permissionManager.ts
package permissions

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// DefaultPermissionTimeoutMs 是默认的权限提示超时。
const DefaultPermissionTimeoutMs = 5 * 60_000

// PermissionRequestOptions 是单次提示的选项。
type PermissionRequestOptions struct {
	Context   context.Context
	TimeoutMs *int
}

// ToolPermissionManagerOptions 是管理器构造选项。
type ToolPermissionManagerOptions struct {
	SessionIDProvider func() string
	// Audit 为 nil 时默认开启；设为 false 时不写审计日志。
	Audit *bool
}

// PendingPermissionRequest 是一个等待回答的权限请求。
type PendingPermissionRequest struct {
	RequestID string
	ToolCall  ToolCallRequest
}

type pendingRequestEntry struct {
	requestID string
	toolCall  ToolCallRequest
	resultCh  chan PermissionRequestResult
	timer     *time.Timer
	stopAbort func()
}

// ToolPermissionManager 是提示注册表，每个引擎/会话一个实例。
type ToolPermissionManager struct {
	mu                sync.Mutex
	pending           map[string]*pendingRequestEntry
	order             []string
	requestCounter    int
	sessionIDProvider func() string
	auditEnabled      bool
	listeners         map[string][]func(map[string]any)
}

// NewToolPermissionManager 创建管理器。
func NewToolPermissionManager(options ToolPermissionManagerOptions) *ToolPermissionManager {
	provider := options.SessionIDProvider
	if provider == nil {
		provider = func() string { return "default" }
	}
	auditEnabled := true
	if options.Audit != nil {
		auditEnabled = *options.Audit
	}
	return &ToolPermissionManager{
		pending:           map[string]*pendingRequestEntry{},
		sessionIDProvider: provider,
		auditEnabled:      auditEnabled,
		listeners:         map[string][]func(map[string]any){},
	}
}

// SetSessionIDProvider 重新绑定会话查询。
func (m *ToolPermissionManager) SetSessionIDProvider(provider func() string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if provider == nil {
		m.sessionIDProvider = func() string { return "default" }
		return
	}
	m.sessionIDProvider = provider
}

// On 注册事件监听器（permissionRequested / permissionResponse）。
func (m *ToolPermissionManager) On(event string, handler func(map[string]any)) {
	m.mu.Lock()
	m.listeners[event] = append(m.listeners[event], handler)
	m.mu.Unlock()
}

func (m *ToolPermissionManager) emit(event string, payload map[string]any) {
	m.mu.Lock()
	handlers := append([]func(map[string]any){}, m.listeners[event]...)
	m.mu.Unlock()
	for _, handler := range handlers {
		handler(payload)
	}
}

func (m *ToolPermissionManager) recordAudit(toolCall ToolCallRequest, decision PermissionAuditDecision, remember bool) {
	if !m.auditEnabled {
		return
	}
	m.mu.Lock()
	provider := m.sessionIDProvider
	m.mu.Unlock()
	sessionID := "default"
	func() {
		defer func() { _ = recover() }()
		if value := provider(); value != "" {
			sessionID = value
		}
	}()
	RecordPermissionDecision(RecordPermissionDecisionInput{
		SessionID: sessionID,
		ToolName:  toolCall.Name,
		Decision:  decision,
		Source:    AuditSourceManual,
		Remember:  remember,
		ToolArgs:  toolCall.Arguments,
	})
}

func resultPayload(requestID string, result PermissionRequestResult) map[string]any {
	payload := map[string]any{
		"requestId": requestID,
		"approved":  result.Approved,
	}
	if result.Decision != "" {
		payload["decision"] = result.Decision
	}
	if result.Remember {
		payload["remember"] = true
	}
	if result.TimedOut {
		payload["timedOut"] = true
	}
	if result.Aborted {
		payload["aborted"] = true
	}
	if result.StopStream {
		payload["stopStream"] = true
	}
	return payload
}

func (m *ToolPermissionManager) stopEntry(entry *pendingRequestEntry) {
	if entry.timer != nil {
		entry.timer.Stop()
	}
	if entry.stopAbort != nil {
		entry.stopAbort()
	}
}

// takeEntry 从待回答表里取出并清理一个请求。
func (m *ToolPermissionManager) takeEntry(requestID string) *pendingRequestEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.pending[requestID]
	if !ok {
		return nil
	}
	delete(m.pending, requestID)
	for i, id := range m.order {
		if id == requestID {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	return entry
}

func (m *ToolPermissionManager) settle(requestID string, result PermissionRequestResult) bool {
	entry := m.takeEntry(requestID)
	if entry == nil {
		return false
	}
	m.stopEntry(entry)
	if result.TimedOut {
		m.recordAudit(entry.toolCall, AuditTimedOut, false)
	}
	// 先广播事件再放行等待方：调用方拿到结果后可能立刻检查事件，晚发的广播会丢。
	m.emit("permissionResponse", resultPayload(requestID, result))
	entry.resultCh <- result
	return true
}

// RequestPermission 发起一次权限提示并等待回答。
func (m *ToolPermissionManager) RequestPermission(toolCall ToolCallRequest, timeoutMs int, options PermissionRequestOptions) PermissionRequestResult {
	effectiveTimeout := timeoutMs
	if options.TimeoutMs != nil {
		effectiveTimeout = *options.TimeoutMs
	}
	m.mu.Lock()
	m.requestCounter++
	requestID := fmt.Sprintf("tool-request-%d", m.requestCounter)
	m.mu.Unlock()

	if options.Context != nil && options.Context.Err() != nil {
		return PermissionRequestResult{Approved: false, Aborted: true}
	}

	entry := &pendingRequestEntry{
		requestID: requestID,
		toolCall:  toolCall,
		resultCh:  make(chan PermissionRequestResult, 1),
	}

	m.mu.Lock()
	m.pending[requestID] = entry
	m.order = append(m.order, requestID)
	if effectiveTimeout > 0 {
		entry.timer = time.AfterFunc(time.Duration(effectiveTimeout)*time.Millisecond, func() {
			m.settle(requestID, PermissionRequestResult{Approved: false, TimedOut: true})
		})
	}
	if options.Context != nil {
		stop := context.AfterFunc(options.Context, func() {
			m.settle(requestID, PermissionRequestResult{Approved: false, Aborted: true})
		})
		entry.stopAbort = func() { stop() }
	}
	m.mu.Unlock()

	m.emit("permissionRequested", map[string]any{
		"requestId": requestID,
		"toolCall":  toolCall,
	})
	return <-entry.resultCh
}

// AnswerRequest 用统一决定词汇回答一个待处理请求。
func (m *ToolPermissionManager) AnswerRequest(requestID string, decision PermissionDecision) bool {
	entry := m.takeEntry(requestID)
	if entry == nil {
		approved := decision == PermissionDecisionOnce || decision == PermissionDecisionSession || decision == PermissionDecisionAlways
		m.emit("permissionResponse", map[string]any{
			"requestId": requestID,
			"approved":  approved,
			"decision":  decision,
		})
		return false
	}
	m.stopEntry(entry)
	approved := decision == PermissionDecisionOnce || decision == PermissionDecisionSession || decision == PermissionDecisionAlways
	result := PermissionRequestResult{
		Approved:   approved,
		Decision:   decision,
		Remember:   decision == PermissionDecisionSession || decision == PermissionDecisionAlways,
		StopStream: decision == PermissionDecisionDenyStop,
	}
	if approved {
		m.recordAudit(entry.toolCall, AuditApproved, result.Remember)
	} else {
		m.recordAudit(entry.toolCall, AuditDenied, result.Remember)
	}
	// 先广播事件再放行等待方：调用方拿到结果后可能立刻检查事件，晚发的广播会丢。
	m.emit("permissionResponse", resultPayload(requestID, result))
	entry.resultCh <- result
	return true
}

// ApproveRequest 批准一个请求。
func (m *ToolPermissionManager) ApproveRequest(requestID string, remember bool) bool {
	decision := PermissionDecisionOnce
	if remember {
		decision = PermissionDecisionSession
	}
	return m.AnswerRequest(requestID, decision)
}

// RejectRequest 拒绝一个请求。
func (m *ToolPermissionManager) RejectRequest(requestID string, stopStream bool) bool {
	decision := PermissionDecisionDeny
	if stopStream {
		decision = PermissionDecisionDenyStop
	}
	return m.AnswerRequest(requestID, decision)
}

// CancelAll 把所有待处理提示结算为拒绝（回合/会话清理）。
func (m *ToolPermissionManager) CancelAll(reason string) int {
	if reason == "" {
		reason = "aborted"
	}
	m.mu.Lock()
	ids := append([]string(nil), m.order...)
	m.mu.Unlock()
	settled := 0
	for _, requestID := range ids {
		result := PermissionRequestResult{Approved: false, Aborted: true}
		if reason == "timedOut" {
			result = PermissionRequestResult{Approved: false, TimedOut: true}
		}
		if m.settle(requestID, result) {
			settled++
		}
	}
	return settled
}

// GetPendingRequest 返回一个待处理请求。
func (m *ToolPermissionManager) GetPendingRequest(requestID string) *PendingPermissionRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.pending[requestID]
	if !ok {
		return nil
	}
	return &PendingPermissionRequest{RequestID: requestID, ToolCall: entry.toolCall}
}

// GetPendingRequestIDs 按发起顺序返回待处理请求 id。
func (m *ToolPermissionManager) GetPendingRequestIDs() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.order...)
}

// GetPendingRequests 按发起顺序返回待处理请求摘要。
func (m *ToolPermissionManager) GetPendingRequests() []PendingPermissionRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]PendingPermissionRequest, 0, len(m.order))
	for _, id := range m.order {
		if entry, ok := m.pending[id]; ok {
			out = append(out, PendingPermissionRequest{RequestID: id, ToolCall: entry.toolCall})
		}
	}
	return out
}

// ToolPermissionManagerDefaultProvider 解析默认会话 id；引擎上下文未落盘时回退 "default"。
// shortcut: core/engine/context 尚未落盘，这里固定回退 "default"；落盘后改为调用 currentEngineConversationId。
func ToolPermissionManagerDefaultProvider() string {
	return "default"
}

// ToolPermissionManagerInstance 是单会话进程的进程级管理器。
var ToolPermissionManagerInstance = func() *ToolPermissionManager {
	manager := NewToolPermissionManager(ToolPermissionManagerOptions{})
	manager.SetSessionIDProvider(ToolPermissionManagerDefaultProvider)
	return manager
}()
