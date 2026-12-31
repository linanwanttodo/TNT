// `-p` 机读契约端到端测试：permission_denials 拒绝码、readiness 字段位置、
// --events-jsonl 脱敏流与 --fail-on-unverified 退出码 3。
package e2e

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func writeDeniedWriteCall(w http.ResponseWriter) {
	writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
		"delta": map[string]any{"tool_calls": []any{map[string]any{
			"index": 0, "id": "call_write", "type": "function",
			"function": map[string]any{"name": "Write"},
		}}},
		"index": 0,
	}}})
	writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
		"delta": map[string]any{"tool_calls": []any{map[string]any{
			"index": 0,
			"function": map[string]any{
				"arguments": `{"filepath":"note.txt","content":"secret-file-content"}`,
			},
		}}},
		"index": 0,
	}}})
	writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
		"delta": map[string]any{}, "index": 0, "finish_reason": "tool_calls",
	}}})
	_, _ = w.Write([]byte("data: [DONE]\n\n"))
}

func deniedWriteHandler() func(w http.ResponseWriter, r *http.Request) {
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
		if streamingRequests == 1 {
			streamHead(w)
			writeDeniedWriteCall(w)
			return
		}
		writeExitCodeAssistantText(w, `{"response":"Could not write the note"}`)
	}
}

func TestHeadlessPermissionDenialContract(t *testing.T) {
	t.Run("stream-json reports the refusal code and exits 0", func(t *testing.T) {
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{CustomHandler: deniedWriteHandler()})
		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--format", "stream-json", "--permission-mode", "default", "--config", ctx.ConfigPath, "write a note"},
			Timeout: 60 * time.Second,
		})
		if result.ExitCode != 0 {
			t.Fatalf("exit = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}
		events := parseEventsStrict(t, result.Stdout)
		last := events[len(events)-1]
		if last["type"] != "result" || last["subtype"] != "success" || last["is_error"] != false {
			t.Fatalf("result line = %v", last)
		}
		denials, _ := last["permission_denials"].([]any)
		if len(denials) != 1 {
			t.Fatalf("permission_denials = %v, want 1\nstdout: %s\nstderr: %s", last["permission_denials"], result.Stdout, result.Stderr)
		}
		denial := denials[0].(map[string]any)
		if denial["tool_name"] != "Write" || denial["tool_use_id"] != "call_write" || denial["code"] != "permission.unattended" {
			t.Fatalf("denial = %v", denial)
		}
		if last["permission_mode"] == "" || last["session_id"] == "" {
			t.Fatalf("result missing identity fields: %v", last)
		}
		foundRefusal := false
		for _, event := range events {
			if event["type"] == "tool-result" && event["refusal_code"] == "permission.unattended" {
				foundRefusal = true
			}
		}
		if !foundRefusal {
			t.Fatalf("no tool-result carried refusal_code: %q", result.Stdout)
		}
	})

	t.Run("--fail-on-unverified exits 3 when work was refused", func(t *testing.T) {
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{CustomHandler: deniedWriteHandler()})
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"-p", "--fail-on-unverified", "--permission-mode", "default", "--config", ctx.ConfigPath, "write a note"},
			Timeout:     60 * time.Second,
			ExpectError: true,
		})
		if result.ExitCode != 3 {
			t.Fatalf("exit = %d, want 3; stderr=%q", result.ExitCode, result.Stderr)
		}
		if !strings.Contains(result.Stderr, "refused 1 tool call(s): Write") {
			t.Fatalf("stderr = %q, want refusal warning", result.Stderr)
		}
	})

	t.Run("events-jsonl is redacted and ends with run_done", func(t *testing.T) {
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{CustomHandler: deniedWriteHandler()})
		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--events-jsonl", "--permission-mode", "default", "--config", ctx.ConfigPath, "write a note"},
			Timeout: 60 * time.Second,
		})
		if result.ExitCode != 0 {
			t.Fatalf("exit = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}
		if strings.Contains(result.Stdout, "secret-file-content") || strings.Contains(result.Stdout, "write a note") {
			t.Fatalf("events-jsonl leaked content: %q", result.Stdout)
		}
		events := parseEventsStrict(t, result.Stdout)
		if len(events) == 0 {
			t.Fatal("no events")
		}
		for index, event := range events {
			if event["schema_version"] != float64(1) || event["sequence"] != float64(index+1) {
				t.Fatalf("event %d lacks schema/sequence: %v", index, event)
			}
		}
		done := events[len(events)-1]
		if done["kind"] != "run_done" || done["ok"] != true || done["permission_denials"] != float64(1) {
			t.Fatalf("run_done = %v", done)
		}
	})

	t.Run("events-jsonl cannot be combined with --format", func(t *testing.T) {
		ctx := createTestContext(t)
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"-p", "--events-jsonl", "--format", "json", "--config", ctx.ConfigPath, "hi"},
			Timeout:     20 * time.Second,
			ExpectError: true,
		})
		if result.ExitCode != 1 {
			t.Fatalf("exit = %d, want 1", result.ExitCode)
		}
		if !strings.Contains(result.Stderr, "--events-jsonl cannot be combined with --format") {
			t.Fatalf("stderr = %q", result.Stderr)
		}
	})

	t.Run("json format carries denial fields beside the answer", func(t *testing.T) {
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{CustomHandler: deniedWriteHandler()})
		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--format", "json", "--permission-mode", "default", "--config", ctx.ConfigPath, "write a note"},
			Timeout: 60 * time.Second,
		})
		if result.ExitCode != 0 {
			t.Fatalf("exit = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(result.Stdout)), &parsed); err != nil {
			t.Fatalf("stdout is not JSON: %v\n%s", err, result.Stdout)
		}
		denials, _ := parsed["permission_denials"].([]any)
		if len(denials) != 1 {
			t.Fatalf("permission_denials = %v", parsed["permission_denials"])
		}
		denial := denials[0].(map[string]any)
		if denial["code"] != "permission.unattended" {
			t.Fatalf("denial code = %v", denial["code"])
		}
		if _, ok := parsed["response"].(string); !ok {
			t.Fatalf("response missing: %v", parsed)
		}
		if parsed["status"] != "success" {
			t.Fatalf("status = %v", parsed["status"])
		}
	})
}
