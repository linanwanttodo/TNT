// /peer 处理器测试（翻译自 peer.test.ts）。
package handlers

import (
	"encoding/json"
	"strings"
	"testing"
)

func peerTestJSON(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(encoded)
}

func TestPeerCommand(t *testing.T) {
	t.Run("turns the question into an explicit Peer tool instruction", func(t *testing.T) {
		result := HandlePeerCommand([]string{"Which", "queue", "design?"})
		if !strings.Contains(result.NewInput, "Call the Peer tool now") {
			t.Fatalf("newInput = %q", result.NewInput)
		}
		want := peerTestJSON(t, map[string]any{"task": "Which queue design?"})
		if !strings.Contains(result.NewInput, want) {
			t.Fatalf("newInput = %q, want JSON %s", result.NewInput, want)
		}
		if result.Output != "" {
			t.Fatalf("output = %q, want empty", result.Output)
		}
	})

	t.Run("passes replica, round and budget flags through", func(t *testing.T) {
		result := HandlePeerCommand([]string{"--replicas", "4", "--rounds", "1", "--budget", "6", "Compare", "the", "options"})
		replicas, rounds, budget := 4, 1, 6
		want := peerTestJSON(t, peerToolArgs{Task: "Compare the options", Replicas: &replicas, Rounds: &rounds, MaxTotalCalls: &budget})
		if !strings.Contains(result.NewInput, want) {
			t.Fatalf("newInput = %q, want JSON %s", result.NewInput, want)
		}
	})

	t.Run("keeps flag-like words inside the question", func(t *testing.T) {
		parsed, err := ParsePeerArgs([]string{"what", "does", "--rounds", "mean", "here?"})
		if err != nil {
			t.Fatalf("ParsePeerArgs: %v", err)
		}
		if parsed.Task != "what does --rounds mean here?" {
			t.Fatalf("task = %q", parsed.Task)
		}
		if parsed.Rounds != nil {
			t.Fatalf("rounds = %v, want nil", *parsed.Rounds)
		}
	})

	t.Run("shows usage instead of running when there is no question", func(t *testing.T) {
		result := HandlePeerCommand(nil)
		if result.NewInput != "" {
			t.Fatalf("newInput = %q", result.NewInput)
		}
		if !strings.Contains(result.Output, "/peer") {
			t.Fatalf("output = %q", result.Output)
		}
		if !result.LocalOnly {
			t.Fatal("localOnly = false, want true")
		}
	})

	t.Run("refuses a flag without a positive number rather than guessing", func(t *testing.T) {
		result := HandlePeerCommand([]string{"--budget", "lots", "question"})
		if result.NewInput != "" {
			t.Fatalf("newInput = %q", result.NewInput)
		}
		if !strings.Contains(result.Output, "--budget") {
			t.Fatalf("output = %q", result.Output)
		}
	})
}
