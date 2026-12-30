// 引擎回调面到事件协议的适配测试。
//
// 来源：extensions/cli/src/stream/eventAdapter.test.ts
package stream

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

type eventStreamFixture struct {
	events    []map[string]any
	adapter   *corestream.AgentEventStream
	callbacks *corestream.StreamCallbacks
	inner     *corestream.StreamCallbacks
	content   []string
	reasoning []string
	toolRes   []string
	toolErr   []string
}

func newEventStreamFixture() *eventStreamFixture {
	f := &eventStreamFixture{}
	f.adapter = corestream.CreateAgentEventStream(corestream.AgentEventStreamOptions{
		SessionID: "session-1",
		TurnID:    "turn-1",
		Emit: func(event map[string]any) {
			f.events = append(f.events, event)
		},
		Now: func() int64 { return 10 },
	})
	f.inner = &corestream.StreamCallbacks{
		OnContent:   func(content string) { f.content = append(f.content, content) },
		OnReasoning: func(delta string) { f.reasoning = append(f.reasoning, delta) },
		OnToolStart: func(string, any, string) {},
		OnToolResult: func(result, toolName string, status string, toolCallID string, toolArgs any) {
			f.toolRes = append(f.toolRes, result+"|"+toolName+"|"+status+"|"+toolCallID)
		},
		OnToolError:             func(errText, toolName string) { f.toolErr = append(f.toolErr, errText+"|"+toolName) },
		OnToolPermissionRequest: func(string, any, string, []core.PermissionPreview, *corestream.ToolPermissionRequestDetails) {},
		OnSystemMessage:         func(string) {},
	}
	f.callbacks = f.adapter.Callbacks(f.inner)
	return f
}

func eventTypes(events []map[string]any) []string {
	types := make([]string, 0, len(events))
	for _, event := range events {
		kind, _ := event["type"].(string)
		types = append(types, kind)
	}
	return types
}

func assertEventTypes(t *testing.T, events []map[string]any, want ...string) {
	t.Helper()
	got := eventTypes(events)
	if len(got) != len(want) {
		t.Fatalf("event types = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("event types = %v, want %v", got, want)
		}
	}
}

func TestAgentEventAdapter(t *testing.T) {
	t.Run("maps answer and reasoning deltas to separate events", func(t *testing.T) {
		f := newEventStreamFixture()
		f.callbacks.OnContent("hello")
		f.callbacks.OnReasoning("thinking")

		assertEventTypes(t, f.events, "content.delta", "reasoning.delta")
		if f.events[0]["delta"] != "hello" || f.events[0]["sessionId"] != "session-1" ||
			f.events[0]["turnId"] != "turn-1" || f.events[0]["seq"] != 1 {
			t.Fatalf("first event = %+v", f.events[0])
		}
		if len(f.content) != 1 || f.content[0] != "hello" {
			t.Fatalf("inner onContent = %v", f.content)
		}
		if len(f.reasoning) != 1 || f.reasoning[0] != "thinking" {
			t.Fatalf("inner onReasoning = %v", f.reasoning)
		}
	})

	t.Run("maps the tool lifecycle without losing the legacy callbacks", func(t *testing.T) {
		f := newEventStreamFixture()
		f.callbacks.OnToolStart("Read", map[string]any{"path": "a"}, "call-1")
		f.callbacks.OnToolResult("body", "Read", "done", "call-1", nil)
		f.callbacks.OnToolError("boom", "Write")

		assertEventTypes(t, f.events, "tool.started", "tool.finished", "tool.finished")
		if f.events[0]["toolName"] != "Read" || f.events[0]["toolCallId"] != "call-1" {
			t.Fatalf("tool.started = %+v", f.events[0])
		}
		if f.events[1]["status"] != "done" || f.events[1]["result"] != "body" || f.events[1]["toolCallId"] != "call-1" {
			t.Fatalf("tool.finished = %+v", f.events[1])
		}
		if f.events[2]["status"] != "errored" || f.events[2]["result"] != "boom" {
			t.Fatalf("tool.finished(error) = %+v", f.events[2])
		}
		if len(f.toolRes) != 1 || f.toolRes[0] != "body|Read|done|call-1" {
			t.Fatalf("inner onToolResult = %v", f.toolRes)
		}
		if len(f.toolErr) != 1 || f.toolErr[0] != "boom|Write" {
			t.Fatalf("inner onToolError = %v", f.toolErr)
		}
	})

	t.Run("maps a permission request and a notice", func(t *testing.T) {
		f := newEventStreamFixture()
		f.callbacks.OnToolPermissionRequest("Edit", map[string]any{"file": "a"}, "req-1", nil, nil)
		f.callbacks.OnSystemMessage("heads up")

		if f.events[0]["type"] != "permission.requested" || f.events[0]["requestId"] != "req-1" ||
			f.events[0]["toolName"] != "Edit" {
			t.Fatalf("permission event = %+v", f.events[0])
		}
		if f.events[1]["type"] != "notice" || f.events[1]["message"] != "heads up" {
			t.Fatalf("notice event = %+v", f.events[1])
		}
	})

	t.Run("publishes controller-only events through the same sequence", func(t *testing.T) {
		f := newEventStreamFixture()
		f.adapter.Publish(map[string]any{"type": "turn.completed", "content": "done"})

		if len(f.events) != 1 {
			t.Fatalf("events = %d, want 1", len(f.events))
		}
		if f.events[0]["type"] != "turn.completed" || f.events[0]["seq"] != 1 {
			t.Fatalf("event = %+v", f.events[0])
		}
		if f.adapter.LastSeq() != 1 {
			t.Fatalf("lastSeq = %d, want 1", f.adapter.LastSeq())
		}
	})
}
