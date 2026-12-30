// 进程级引擎事件扇出，供非调用方的表面（例如 SSE 端点）消费。
// 来源：core/protocol/eventBus.ts
package protocol

import "sync"

type agentEventListener func(event AgentEvent)

var (
	agentEventBusMu sync.Mutex
	agentListeners  = map[int]agentEventListener{}
	listenerSeq     int
)

// PublishAgentEvent 把事件分发给所有订阅者。
func PublishAgentEvent(event AgentEvent) {
	agentEventBusMu.Lock()
	listeners := make([]agentEventListener, 0, len(agentListeners))
	for _, l := range agentListeners {
		listeners = append(listeners, l)
	}
	agentEventBusMu.Unlock()
	for _, listener := range listeners {
		listener(event)
	}
}

// SubscribeAgentEvents 订阅事件；sessionID 非空时只收该会话的事件。
// 返回取消订阅函数。
func SubscribeAgentEvents(listener func(event AgentEvent), sessionID string) func() {
	scoped := func(event AgentEvent) {
		if sessionID == "" || event.SessionID == sessionID {
			listener(event)
		}
	}
	agentEventBusMu.Lock()
	listenerSeq++
	id := listenerSeq
	agentListeners[id] = scoped
	agentEventBusMu.Unlock()
	return func() {
		agentEventBusMu.Lock()
		delete(agentListeners, id)
		agentEventBusMu.Unlock()
	}
}

// ResetAgentEventBus 清空全部订阅者（测试用）。
func ResetAgentEventBus() {
	agentEventBusMu.Lock()
	agentListeners = map[int]agentEventListener{}
	agentEventBusMu.Unlock()
}
