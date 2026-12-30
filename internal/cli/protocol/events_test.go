// 协议事件序号、防重闸门与命令 id 的测试。
//
// 来源：extensions/cli/src/protocol/events.test.ts
package protocol

import (
	"strings"
	"testing"
)

func TestAgentEventSequence(t *testing.T) {
	t.Run("stamps one turn with a monotonic seq and a stable identity", func(t *testing.T) {
		seq := CreateEventSequence("session-1", "turn-1", func() int64 { return 42 })
		first := seq.Next(AgentEvent{Type: "content.delta", Delta: "a"})
		second := seq.Next(AgentEvent{Type: "content.delta", Delta: "b"})

		if first.SessionID != "session-1" || first.TurnID != "turn-1" || first.Seq != 1 || first.Timestamp != 42 {
			t.Fatalf("unexpected first envelope: %+v", first)
		}
		if second.Seq != 2 {
			t.Fatalf("second seq = %d, want 2", second.Seq)
		}
		if seq.LastSeq() != 2 {
			t.Fatalf("lastSeq = %d, want 2", seq.LastSeq())
		}
	})

	t.Run("drops an event the surface has already passed", func(t *testing.T) {
		seq := CreateEventSequence("session-1", "turn-1", nil)
		gate := NewEventGate()
		first := seq.Next(AgentEvent{Type: "turn.started", Model: "m", HistoryLength: 0})
		second := seq.Next(AgentEvent{Type: "content.delta", Delta: "x"})

		if !gate.Accept(first) {
			t.Fatal("first event should be accepted")
		}
		if !gate.Accept(second) {
			t.Fatal("second event should be accepted")
		}
		if gate.Accept(first) {
			t.Fatal("replayed first event should be dropped")
		}
	})

	t.Run("keeps watermarks separate per turn", func(t *testing.T) {
		gate := NewEventGate()
		firstTurn := CreateEventSequence("s", "turn-1", nil)
		secondTurn := CreateEventSequence("s", "turn-2", nil)

		if !gate.Accept(firstTurn.Next(AgentEvent{Type: "notice", Message: "a"})) {
			t.Fatal("turn-1 notice should be accepted")
		}
		if !gate.Accept(secondTurn.Next(AgentEvent{Type: "notice", Message: "b"})) {
			t.Fatal("turn-2 notice should be accepted")
		}
	})
}

func TestAgentCommandIdentity(t *testing.T) {
	id := CreateCommandID(func() int64 { return 7 })
	if !strings.HasPrefix(id, "cmd-7-") {
		t.Fatalf("command id %q does not start with cmd-7-", id)
	}
}
