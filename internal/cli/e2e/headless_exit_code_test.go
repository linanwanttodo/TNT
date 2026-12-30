// headless 退出码与轮次结束原因（turn-end）的对应关系端到端测试。
// 来源：extensions/cli/e2e/headless-exit-code.test.ts
package e2e

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const repeatedExitCodeLine = "the build fails because the generated client is missing the required export"

const (
	behaviourAlwaysTool   = "always-tool"
	behaviourToolThenText = "tool-then-text"
	behaviourRepeatText   = "repeat-text"
)

func writeExitCodeToolCall(w http.ResponseWriter) {
	writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
		"delta": map[string]any{"tool_calls": []any{map[string]any{
			"index": 0, "id": "call_list", "type": "function",
			"function": map[string]any{"name": "list_files"},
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
		"delta": map[string]any{}, "index": 0, "finish_reason": "tool_calls",
	}}})
	_, _ = w.Write([]byte("data: [DONE]\n\n"))
}

func writeExitCodeAssistantText(w http.ResponseWriter, text string) {
	streamHead(w)
	writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
		"delta": map[string]any{"content": text}, "index": 0,
	}}})
	writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
		"delta": map[string]any{}, "index": 0, "finish_reason": "stop",
	}}})
	_, _ = w.Write([]byte("data: [DONE]\n\n"))
}

func exitCodeHandler(behaviour string) func(w http.ResponseWriter, r *http.Request) {
	streamingRequests := 0
	return func(w http.ResponseWriter, r *http.Request) {
		body := readJSONBody(r)
		if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("not found"))
			return
		}
		if body["stream"] == false {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "title", "object": "chat.completion", "created": 0, "model": "gpt-4",
				"choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": "Title"}}},
			})
			return
		}
		streamingRequests++
		if behaviour == behaviourAlwaysTool {
			streamHead(w)
			writeExitCodeToolCall(w)
			return
		}
		if behaviour == behaviourToolThenText && streamingRequests == 1 {
			streamHead(w)
			writeExitCodeToolCall(w)
			return
		}
		if behaviour == behaviourRepeatText {
			lines := []string{repeatedExitCodeLine, repeatedExitCodeLine, repeatedExitCodeLine, repeatedExitCodeLine}
			writeExitCodeAssistantText(w, strings.Join(lines, "\n"))
			return
		}
		writeExitCodeAssistantText(w, "Done after the tool round")
	}
}

func startExitCodeFixture(t *testing.T, behaviour string) *CLITestContext {
	t.Helper()
	ctx := createTestContext(t)
	setupMockLLMTest(t, ctx, MockLLMServerOptions{CustomHandler: exitCodeHandler(behaviour)})
	settingsDir := filepath.Join(ctx.TestDir, ".tnt")
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatalf("mkdir .tnt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(settingsDir, "settings.json"), []byte(`{"locale":"en"}`), 0o644); err != nil {
		t.Fatalf("write settings.json: %v", err)
	}
	return ctx
}

func TestHeadlessExitCode(t *testing.T) {
	t.Run("fails when --max-steps ends the turn before the model answers", func(t *testing.T) {
		ctx := startExitCodeFixture(t, behaviourAlwaysTool)
		result := runCLI(t, ctx, CLIRunOptions{
			Args: []string{
				"--max-steps", "1", "--auto", "-p", "--config", ctx.ConfigPath,
				"--format", "stream-json", "keep asking for tools",
			},
			Timeout:     60 * time.Second,
			ExpectError: true,
		})
		if result.ExitCode != 1 {
			t.Errorf("exit code = %d, want 1", result.ExitCode)
		}
		events := parseEventsStrict(t, result.Stdout)
		if !hasEvent(events, "turn-end", "reason", "max_steps") {
			t.Errorf("missing turn-end max_steps event: %q", result.Stdout)
		}
		if !hasEvent(events, "result", "subtype", "error") {
			t.Errorf("missing result error event: %q", result.Stdout)
		}
		if !strings.Contains(result.Stderr, "step limit") {
			t.Errorf("stderr = %q, want \"step limit\"", result.Stderr)
		}
		if !strings.Contains(result.Stderr, "may be incomplete") {
			t.Errorf("stderr = %q, want \"may be incomplete\"", result.Stderr)
		}
	})

	t.Run("succeeds when the model answers after its tool round without a ceiling", func(t *testing.T) {
		ctx := startExitCodeFixture(t, behaviourToolThenText)
		result := runCLI(t, ctx, CLIRunOptions{
			Args: []string{
				"--auto", "-p", "--config", ctx.ConfigPath,
				"--format", "stream-json", "use one tool, then answer",
			},
			Timeout: 60 * time.Second,
		})
		events := parseEventsStrict(t, result.Stdout)
		if !hasEvent(events, "turn-end", "reason", "no_tool_calls") {
			t.Errorf("missing turn-end no_tool_calls event: %q", result.Stdout)
		}
		if !hasEvent(events, "result", "subtype", "success") {
			t.Errorf("missing result success event: %q", result.Stdout)
		}
		if !strings.Contains(result.Stdout, "Done after the tool round") {
			t.Errorf("stdout = %q", result.Stdout)
		}
		if result.ExitCode != 0 {
			t.Errorf("exit code = %d, want 0", result.ExitCode)
		}
	})

	t.Run("fails when repeated output ends the turn", func(t *testing.T) {
		ctx := startExitCodeFixture(t, behaviourRepeatText)
		result := runCLI(t, ctx, CLIRunOptions{
			Args: []string{
				"--auto", "-p", "--config", ctx.ConfigPath,
				"--format", "stream-json", "repeat yourself",
			},
			Timeout:     60 * time.Second,
			ExpectError: true,
		})
		events := parseEventsStrict(t, result.Stdout)
		if !hasEvent(events, "turn-end", "reason", "loop_detected") {
			t.Errorf("missing turn-end loop_detected event: %q", result.Stdout)
		}
		if !strings.Contains(result.Stderr, "repeated itself") {
			t.Errorf("stderr = %q, want \"repeated itself\"", result.Stderr)
		}
		if result.ExitCode != 1 {
			t.Errorf("exit code = %d, want 1", result.ExitCode)
		}
	})
}
