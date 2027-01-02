// 子代理树：只读订阅 agent 事件总线，跟踪委托运行的开始/结束/失败，
// 并在结束时从执行器保存的子 transcript 补齐工具/token 计数。
// 只读现有表面：事件总线与会话存储，不为该视图新增服务或会话字段。
//
// 来源：extensions/cli/src/ui/hooks/useSubagentTree.ts
package hooks

import (
	"fmt"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/protocol"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

// 测试可在包内替换的依赖（对应 TS 的 vi.mock）。
var (
	subagentTreeSubscribeAgentEvents = protocol.SubscribeAgentEvents
	subagentTreeCurrentSessionID     = session.GetCurrentSessionID
	subagentTreeListSubagentSessions = session.ListSubagentSessions
	subagentTreeLoadSessionByID      = session.LoadSessionByID
)

// CurrentSessionIDSafe 返回当前打开的会话 id；没有时返回 nil（对应 undefined）。
func CurrentSessionIDSafe() *string {
	var id string
	func() {
		defer func() { _ = recover() }()
		id = subagentTreeCurrentSessionID()
	}()
	if id == "" {
		return nil
	}
	return &id
}

func subagentTreeFirstLine(text string) string {
	if idx := strings.Index(text, "\n"); idx >= 0 {
		text = text[:idx]
	}
	return strings.TrimSpace(text)
}

// UseSubagentTreeOptions 是树的跟踪选项。
type UseSubagentTreeOptions struct {
	// ParentSessionID 是树跟随的父会话；子代理生命周期事件携带该 id，
	// 另一会话的轮次不会渗入本 TUI 的树。
	ParentSessionID string
}

// SubagentTreeHook 对应 useSubagentTree：维护实时条目并订阅事件总线。
type SubagentTreeHook struct {
	mu              sync.Mutex
	entries         []ui.SubagentTreeEntry
	parentSessionID string
	onChange        func([]ui.SubagentTreeEntry)
	unsubscribe     func()

	counter          int
	cancelled        bool
	runningByType    map[string][]string
	runningBySession map[string]string
	childIDsAtStart  map[string]map[string]bool
	claimedChildren  map[string]bool
}

// UseSubagentTree 创建子代理树跟踪器并立即订阅。
func UseSubagentTree(options ...UseSubagentTreeOptions) *SubagentTreeHook {
	hook := &SubagentTreeHook{
		entries:          []ui.SubagentTreeEntry{},
		runningByType:    map[string][]string{},
		runningBySession: map[string]string{},
		childIDsAtStart:  map[string]map[string]bool{},
		claimedChildren:  map[string]bool{},
	}
	if len(options) > 0 {
		hook.parentSessionID = options[0].ParentSessionID
	}
	hook.unsubscribe = subagentTreeSubscribeAgentEvents(hook.handleEvent, "")
	return hook
}

// OnChange 注册条目变化回调。
func (h *SubagentTreeHook) OnChange(callback func([]ui.SubagentTreeEntry)) {
	h.mu.Lock()
	h.onChange = callback
	h.mu.Unlock()
}

// Entries 返回当前条目的副本。
func (h *SubagentTreeHook) Entries() []ui.SubagentTreeEntry {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]ui.SubagentTreeEntry(nil), h.entries...)
}

// Close 退订事件总线（对应组件卸载清理）。
func (h *SubagentTreeHook) Close() {
	h.mu.Lock()
	h.cancelled = true
	unsub := h.unsubscribe
	h.unsubscribe = nil
	h.mu.Unlock()
	if unsub != nil {
		unsub()
	}
}

// resolveParent 返回父会话 id；空切片表示尚未有会话。
func (h *SubagentTreeHook) resolveParent() *string {
	h.mu.Lock()
	parent := h.parentSessionID
	h.mu.Unlock()
	if parent != "" {
		return &parent
	}
	return CurrentSessionIDSafe()
}

func (h *SubagentTreeHook) matchesSession(event protocol.AgentEvent) bool {
	parent := h.resolveParent()
	return parent == nil || event.SessionID == *parent
}

func (h *SubagentTreeHook) snapshotForNotify() ([]ui.SubagentTreeEntry, func([]ui.SubagentTreeEntry), bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cancelled {
		return nil, nil, true
	}
	return append([]ui.SubagentTreeEntry(nil), h.entries...), h.onChange, false
}

func (h *SubagentTreeHook) notifySnapshot() {
	snapshot, cb, cancelled := h.snapshotForNotify()
	if cancelled || cb == nil {
		return
	}
	cb(snapshot)
}

func (h *SubagentTreeHook) patch(id string, mutate func(entry *ui.SubagentTreeEntry)) {
	h.mu.Lock()
	for i := range h.entries {
		if h.entries[i].ID == id {
			mutate(&h.entries[i])
			break
		}
	}
	h.mu.Unlock()
	h.notifySnapshot()
}

func (h *SubagentTreeHook) loadUsage(id, agentType string, knownChildren map[string]bool) {
	parent := h.resolveParent()
	if parent == nil {
		return
	}
	children := subagentTreeListSubagentSessions(*parent)
	h.mu.Lock()
	childID := ""
	for _, child := range children {
		if child.SubagentType == agentType && !knownChildren[child.SessionID] && !h.claimedChildren[child.SessionID] {
			childID = child.SessionID
			break
		}
	}
	if childID == "" {
		h.mu.Unlock()
		return
	}
	h.claimedChildren[childID] = true
	h.mu.Unlock()

	loaded := subagentTreeLoadSessionByID(childID)
	if loaded == nil {
		return
	}
	usage := ui.DeriveSubagentUsage(loaded.History)
	h.patch(id, func(entry *ui.SubagentTreeEntry) {
		toolUses := usage.ToolUses
		entry.ToolUses = &toolUses
		if usage.Tokens != nil {
			tokens := *usage.Tokens
			entry.Tokens = &tokens
		}
	})
}

func (h *SubagentTreeHook) handleEvent(event protocol.AgentEvent) {
	switch event.Type {
	case "subagent.started":
		if !h.matchesSession(event) {
			return
		}
		known := map[string]bool{}
		if parent := h.resolveParent(); parent != nil {
			for _, child := range subagentTreeListSubagentSessions(*parent) {
				known[child.SessionID] = true
			}
		}
		h.mu.Lock()
		h.counter++
		id := fmt.Sprintf("subagent-%d", h.counter)
		h.childIDsAtStart[id] = known
		h.runningByType[event.AgentName] = append(h.runningByType[event.AgentName], id)
		if event.ChildSessionID != "" {
			h.runningBySession[event.ChildSessionID] = id
		}
		if h.cancelled {
			h.mu.Unlock()
			return
		}
		h.entries = append(h.entries, ui.SubagentTreeEntry{
			ID:          id,
			AgentType:   event.AgentName,
			Description: subagentTreeFirstLine(event.Prompt),
			Status:      ui.SubagentStatusRunning,
			StartedAt:   event.Timestamp,
		})
		h.mu.Unlock()
		h.notifySnapshot()
		return

	case "subagent.finished":
		if !h.matchesSession(event) {
			return
		}
		h.mu.Lock()
		var id string
		if event.ChildSessionID != "" {
			id = h.runningBySession[event.ChildSessionID]
		} else if siblings := h.runningByType[event.AgentName]; len(siblings) > 0 {
			id = siblings[0]
			h.runningByType[event.AgentName] = siblings[1:]
		}
		if id == "" {
			h.mu.Unlock()
			return
		}
		if event.ChildSessionID != "" {
			delete(h.runningBySession, event.ChildSessionID)
		}
		knownChildren := h.childIDsAtStart[id]
		if knownChildren == nil {
			knownChildren = map[string]bool{}
		}
		delete(h.childIDsAtStart, id)
		h.mu.Unlock()

		success := event.Success != nil && *event.Success
		cancelled := event.Cancelled != nil && *event.Cancelled
		status := ui.SubagentStatusFailed
		if cancelled {
			status = ui.SubagentStatusCancelled
		} else if success {
			status = ui.SubagentStatusDone
		}
		errorText := ""
		if !success && event.Content != nil {
			errorText = subagentTreeFirstLine(*event.Content)
		}
		finishedAt := event.Timestamp
		h.patch(id, func(entry *ui.SubagentTreeEntry) {
			entry.Status = status
			entry.FinishedAt = &finishedAt
			entry.Error = errorText
		})
		// 执行器先保存子 transcript 再发 finish 事件，随后即可读取计数。
		h.loadUsage(id, event.AgentName, knownChildren)
		return

	case "subagent.ping", "subagent.steered":
		if !h.matchesSession(event) {
			return
		}
		h.mu.Lock()
		var id string
		if event.ChildSessionID != "" {
			id = h.runningBySession[event.ChildSessionID]
		} else if siblings := h.runningByType[event.AgentName]; len(siblings) > 0 {
			id = siblings[len(siblings)-1]
		}
		h.mu.Unlock()
		if id != "" {
			content := ""
			if event.Content != nil {
				content = subagentTreeFirstLine(*event.Content)
			}
			status := ui.SubagentStatusRunning
			info := i18n.T("uiHooks.steered", map[string]any{"content": content})
			if event.Type == "subagent.ping" {
				status = ui.SubagentStatusWaitingInput
				info = i18n.T("uiHooks.waitingForParent", map[string]any{"content": content})
			}
			h.patch(id, func(entry *ui.SubagentTreeEntry) {
				entry.Status = status
				entry.LastToolInfo = info
			})
		}
		return

	case "session.changed":
		if !h.matchesSession(event) {
			return
		}
		h.mu.Lock()
		if h.cancelled {
			h.mu.Unlock()
			return
		}
		h.runningByType = map[string][]string{}
		h.childIDsAtStart = map[string]map[string]bool{}
		h.claimedChildren = map[string]bool{}
		h.entries = []ui.SubagentTreeEntry{}
		h.mu.Unlock()
		h.notifySnapshot()
		return
	}
}
