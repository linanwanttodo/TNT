// LiveHub 绑定、远端文字转发、屏幕命令与事件投影的测试。
//
// 来源：extensions/cli/src/protocol/liveHub.test.ts
package protocol

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

type hubRuntimeOverrides struct {
	runtimeID string
	session   func() LiveSessionInfo
}

func testRuntime(t *testing.T, overrides hubRuntimeOverrides) (*LiveRuntime, *[]string, *[]string) {
	t.Helper()
	var userMessages []string
	var commands []string
	session := func() LiveSessionInfo {
		return LiveSessionInfo{SessionID: "session-1", Title: "live", WorkspaceDirectory: "/tmp"}
	}
	if overrides.session != nil {
		session = overrides.session
	}
	id := "tui-test"
	if overrides.runtimeID != "" {
		id = overrides.runtimeID
	}
	return &LiveRuntime{
		RuntimeID: id,
		HandleUserMessage: func(text string) {
			userMessages = append(userMessages, text)
		},
		Session:      session,
		WorkingDir:   func() string { return "/tmp" },
		ProviderInfo: func() (string, string) { return "test", "model-a" },
		RunCommand: func(ctx context.Context, name string, args []string) (string, error) {
			commands = append(commands, name+" "+strings.Join(args, " "))
			return "status output", nil
		},
		SelectSession: func(sessionID string) error { return nil },
	}, &userMessages, &commands
}

func captureEvents() (*[]AgentEvent, func()) {
	var events []AgentEvent
	var mu sync.Mutex
	stop := SubscribeAgentEvents(func(event AgentEvent) {
		mu.Lock()
		events = append(events, event)
		mu.Unlock()
	})
	return &events, stop
}

func eventTypes(events []AgentEvent) []string {
	out := make([]string, len(events))
	for i, event := range events {
		out[i] = event.Type
	}
	return out
}

func TestLiveHub(t *testing.T) {
	setup := func(t *testing.T) {
		ResetLiveHubForTesting()
		ResetAgentEventBus()
		t.Cleanup(func() {
			ResetLiveHubForTesting()
			ResetAgentEventBus()
		})
	}

	t.Run("binds one runtime and replaces it on a second bind", func(t *testing.T) {
		setup(t)
		first, _, _ := testRuntime(t, hubRuntimeOverrides{})
		second, _, _ := testRuntime(t, hubRuntimeOverrides{runtimeID: "tui-second"})
		LiveHubSingleton.Bind(first)
		if LiveHubSingleton.Current() != first {
			t.Fatal("first runtime should be bound")
		}
		LiveHubSingleton.Bind(second)
		if LiveHubSingleton.Current() != second {
			t.Fatal("second bind should replace the first")
		}
		LiveHubSingleton.Unbind(first.RuntimeID)
		if LiveHubSingleton.Current() != second {
			t.Fatal("unbinding the old id must not clear the new runtime")
		}
		LiveHubSingleton.Unbind(second.RuntimeID)
		if LiveHubSingleton.IsBound() {
			t.Fatal("hub should be unbound")
		}
	})

	t.Run("hands ordinary browser text to the TUI turn", func(t *testing.T) {
		setup(t)
		rt, messages, commands := testRuntime(t, hubRuntimeOverrides{})
		LiveHubSingleton.Bind(rt)
		outcome, err := LiveHubSingleton.AcceptRemoteText("请修复登录")
		if err != nil {
			t.Fatal(err)
		}
		if outcome.Kind != "sent" {
			t.Fatalf("outcome = %+v, want sent", outcome)
		}
		if len(*messages) != 1 || (*messages)[0] != "请修复登录" {
			t.Fatalf("messages = %v", *messages)
		}
		if len(*commands) != 0 {
			t.Fatalf("runCommand should not run, got %v", *commands)
		}
	})

	t.Run("runs a screen command on the TUI side instead of sending it to the model", func(t *testing.T) {
		setup(t)
		rt, messages, commands := testRuntime(t, hubRuntimeOverrides{})
		events, stop := captureEvents()
		LiveHubSingleton.Bind(rt)
		outcome, err := LiveHubSingleton.AcceptRemoteText("/status")
		stop()
		if err != nil {
			t.Fatal(err)
		}
		if outcome.Kind != "command" || outcome.Output != "status output" {
			t.Fatalf("outcome = %+v", outcome)
		}
		if len(*commands) != 1 || (*commands)[0] != "status " {
			t.Fatalf("commands = %v", *commands)
		}
		if len(*messages) != 0 {
			t.Fatalf("handleUserMessage should not be called: %v", *messages)
		}
		got := eventTypes(*events)
		want := []string{"session.changed", "turn.started", "content.delta", "turn.completed"}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("event types = %v, want %v", got, want)
		}
	})

	t.Run("answers unbound when no TUI is attached", func(t *testing.T) {
		setup(t)
		outcome, err := LiveHubSingleton.AcceptRemoteText("hi")
		if err != nil {
			t.Fatal(err)
		}
		if outcome.Kind != "unbound" {
			t.Fatalf("outcome = %+v, want unbound", outcome)
		}
	})

	t.Run("publishes the terminal's accepted input and the streamed answer", func(t *testing.T) {
		setup(t)
		rt, _, _ := testRuntime(t, hubRuntimeOverrides{})
		events, stop := captureEvents()
		LiveHubSingleton.Bind(rt)
		LiveHubSingleton.PublishTurnStarted("本地打的字")
		LiveHubSingleton.PublishContent("回答")
		LiveHubSingleton.PublishTurnCompleted(TurnCompletedOptions{})
		stop()

		var started *AgentEvent
		for i := range *events {
			if (*events)[i].Type == "turn.started" {
				started = &(*events)[i]
			}
		}
		if started == nil || started.UserInput != "本地打的字" {
			t.Fatalf("turn.started = %+v", started)
		}
		got := eventTypes(*events)
		want := []string{"session.changed", "turn.started", "content.delta", "turn.completed"}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("event types = %v, want %v", got, want)
		}
	})

	t.Run("asks for the session id on every event, so /clear is not shared as old", func(t *testing.T) {
		setup(t)
		currentID := "before"
		rt, _, _ := testRuntime(t, hubRuntimeOverrides{
			session: func() LiveSessionInfo {
				return LiveSessionInfo{SessionID: currentID, Title: "live", WorkspaceDirectory: "/tmp"}
			},
		})
		events, stop := captureEvents()
		LiveHubSingleton.Bind(rt)
		currentID = "after-clear"
		LiveHubSingleton.PublishTurnStarted("new session")
		stop()

		var bound, turn *AgentEvent
		for i := range *events {
			if (*events)[i].Type == "session.changed" {
				bound = &(*events)[i]
			}
			if (*events)[i].Type == "turn.started" {
				turn = &(*events)[i]
			}
		}
		if bound == nil || bound.SessionID != "before" {
			t.Fatalf("session.changed sessionId = %v, want before", bound)
		}
		if turn == nil || turn.SessionID != "after-clear" {
			t.Fatalf("turn.started sessionId = %v, want after-clear", turn)
		}
	})

	t.Run("carries the turn ledger through the terminal event", func(t *testing.T) {
		setup(t)
		rt, _, _ := testRuntime(t, hubRuntimeOverrides{})
		events, stop := captureEvents()
		LiveHubSingleton.Bind(rt)
		LiveHubSingleton.PublishTurnCompleted(TurnCompletedOptions{
			Usage: &TurnUsageProjection{InputTokens: 1200, OutputTokens: 300, CacheReadTokens: 900, Cost: 0.0042, Rounds: 2},
		})
		stop()
		var completed *AgentEvent
		for i := range *events {
			if (*events)[i].Type == "turn.completed" {
				completed = &(*events)[i]
			}
		}
		if completed == nil || completed.TurnTotals == nil ||
			completed.TurnTotals.InputTokens != 1200 || completed.TurnTotals.OutputTokens != 300 ||
			completed.TurnTotals.Cost != 0.0042 {
			t.Fatalf("turn.completed = %+v", completed)
		}
	})

	t.Run("marks a session switch on the browser side", func(t *testing.T) {
		setup(t)
		rt, _, _ := testRuntime(t, hubRuntimeOverrides{})
		events, stop := captureEvents()
		LiveHubSingleton.Bind(rt)
		LiveHubSingleton.NotifySessionChanged()
		stop()
		count := 0
		for _, event := range *events {
			if event.Type == "session.changed" {
				count++
			}
		}
		if count != 2 {
			t.Fatalf("session.changed count = %d, want 2", count)
		}
	})

	_ = time.Now
}
