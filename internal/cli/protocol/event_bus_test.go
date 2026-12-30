// 会话范围内的事件总线测试。
//
// 来源：extensions/cli/src/protocol/eventBus.test.ts
package protocol

import "testing"

func notice(sessionID, message string) AgentEvent {
	return AgentEvent{
		Type:      "notice",
		SessionID: sessionID,
		TurnID:    "turn-1",
		Seq:       1,
		Timestamp: 1,
		Message:   message,
	}
}

func TestSessionScopedAgentEvents(t *testing.T) {
	t.Run("does not deliver another session's events to a scoped listener", func(t *testing.T) {
		ResetAgentEventBus()
		defer ResetAgentEventBus()
		var received []AgentEvent
		stop := SubscribeAgentEvents(func(event AgentEvent) { received = append(received, event) }, "session-a")
		defer stop()

		PublishAgentEvent(notice("session-a", "own"))
		PublishAgentEvent(notice("session-b", "foreign"))

		if len(received) != 1 || received[0].Message != "own" {
			t.Fatalf("unexpected received events: %+v", received)
		}
	})

	t.Run("keeps the unscoped bus available to process-wide observers", func(t *testing.T) {
		ResetAgentEventBus()
		defer ResetAgentEventBus()
		var received []AgentEvent
		stop := SubscribeAgentEvents(func(event AgentEvent) { received = append(received, event) })
		defer stop()

		PublishAgentEvent(notice("session-a", "one"))
		PublishAgentEvent(notice("session-b", "two"))

		if len(received) != 2 {
			t.Fatalf("received %d events, want 2", len(received))
		}
	})
}
