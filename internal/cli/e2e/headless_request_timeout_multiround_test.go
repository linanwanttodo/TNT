// `--request-timeout` 覆盖同一轮里多个工具往返的端到端测试。
// 来源：extensions/cli/e2e/headless-request-timeout-multiround.test.ts
package e2e

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHeadlessRequestTimeoutMultiround(t *testing.T) {
	ctx := createTestContext(t)
	setupMockLLMTest(t, ctx, MockLLMServerOptions{
		CustomHandler: func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte("not found"))
				return
			}
			time.Sleep(1200 * time.Millisecond)
			streamHead(w)
			writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
				"delta": map[string]any{"tool_calls": []any{map[string]any{
					"index": 0, "id": fmt.Sprintf("call_%d", time.Now().UnixMilli()),
					"type": "function", "function": map[string]any{"name": "list_files"},
				}}},
				"index": 0,
			}}})
			writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
				"delta": map[string]any{"tool_calls": []any{map[string]any{
					"index": 0, "function": map[string]any{"arguments": "{}"},
				}}},
				"index": 0,
			}}})
			writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
				"delta": map[string]any{}, "finish_reason": "tool_calls",
			}}})
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		},
	})
	settingsDir := filepath.Join(ctx.TestDir, ".tnt")
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatalf("mkdir .tnt: %v", err)
	}
	writeFileT(t, filepath.Join(settingsDir, "settings.json"), `{"locale":"en"}`)

	t.Run("stops the turn at the bound, not the round trip", func(t *testing.T) {
		started := time.Now()
		result := runCLI(t, ctx, CLIRunOptions{
			Args: []string{
				"--request-timeout", "3", "--auto", "-p", "--config", ctx.ConfigPath,
				"--format", "stream-json", "keep asking for tools",
			},
			Timeout:     60 * time.Second,
			ExpectError: true,
		})
		events := parseEventsStrict(t, result.Stdout)
		elapsed := time.Since(started)

		toolStarts := 0
		for _, event := range events {
			if event["type"] == "tool-start" {
				toolStarts++
			}
		}
		if toolStarts == 0 {
			t.Errorf("expected at least one tool-start event: %q", result.Stdout)
		}
		if !hasEvent(events, "turn-end", "reason", "request_timeout") {
			t.Errorf("missing turn-end request_timeout event: %q", result.Stdout)
		}
		if !hasEvent(events, "result", "subtype", "error") {
			t.Errorf("missing result error event: %q", result.Stdout)
		}
		if result.ExitCode != 1 {
			t.Errorf("exit code = %d, want 1", result.ExitCode)
		}
		if elapsed >= 20*time.Second {
			t.Errorf("elapsed = %s, want < 20s", elapsed)
		}
		if elapsed < 3*time.Second {
			t.Errorf("elapsed = %s, want >= 3s", elapsed)
		}
	})

	t.Run("leaves the turn alone when the bound is far away", func(t *testing.T) {
		result := runCLI(t, ctx, CLIRunOptions{
			Args: []string{
				"--request-timeout", "60", "--max-steps", "2", "--auto",
				"-p", "--config", ctx.ConfigPath,
				"--format", "stream-json", "keep asking for tools",
			},
			Timeout:     60 * time.Second,
			ExpectError: true,
		})
		events := parseEventsStrict(t, result.Stdout)
		var ends []map[string]any
		for _, event := range events {
			if event["type"] == "turn-end" {
				ends = append(ends, event)
			}
		}
		if len(ends) == 0 {
			t.Fatalf("no turn-end event: %q", result.Stdout)
		}
		hasMaxSteps := false
		for _, event := range ends {
			if event["reason"] == "request_timeout" {
				t.Errorf("unexpected request_timeout turn-end: %v", event)
			}
			if event["reason"] == "max_steps" {
				hasMaxSteps = true
			}
		}
		if !hasMaxSteps {
			t.Errorf("missing max_steps turn-end: %q", result.Stdout)
		}
	})
}
