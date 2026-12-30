// headless 截止时间（deadline）端到端测试：超时必须能停掉正在跑的工具，并在截断时不再发起标题/修复调用。
// 来源：extensions/cli/e2e/headless-deadline.test.ts
package e2e

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func sleepForeverCommand() string {
	if runtime.GOOS == "windows" {
		return "Start-Sleep -Seconds 30"
	}
	return "sleep 30"
}

func streamHead(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
}

func streamToolCallResponse(w http.ResponseWriter, name string, args any) {
	streamHead(w)
	writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
		"delta": map[string]any{"tool_calls": []any{map[string]any{
			"index": 0, "id": "call_slow", "type": "function",
			"function": map[string]any{"name": name},
		}}},
		"index": 0,
	}}})
	rawArgs, _ := json.Marshal(args)
	writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
		"delta": map[string]any{"tool_calls": []any{map[string]any{
			"index": 0, "function": map[string]any{"arguments": string(rawArgs)},
		}}},
		"index": 0,
	}}})
	writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
		"delta": map[string]any{}, "index": 0, "finish_reason": "tool_calls",
	}}})
	_, _ = w.Write([]byte("data: [DONE]\n\n"))
}

func streamTextResponse(w http.ResponseWriter, text string) {
	streamHead(w)
	writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
		"delta": map[string]any{"content": text}, "index": 0,
	}}})
	writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
		"delta": map[string]any{}, "index": 0, "finish_reason": "stop",
	}}})
	_, _ = w.Write([]byte("data: [DONE]\n\n"))
}

// streamTextAndToolCallResponse 发出一条同时含文本和工具调用的 assistant 消息。
func streamTextAndToolCallResponse(w http.ResponseWriter, text, name string, args any) {
	streamHead(w)
	writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
		"delta": map[string]any{"content": text}, "index": 0,
	}}})
	writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
		"delta": map[string]any{"tool_calls": []any{map[string]any{
			"index": 0, "id": "call_after_text", "type": "function",
			"function": map[string]any{"name": name},
		}}},
		"index": 0,
	}}})
	rawArgs, _ := json.Marshal(args)
	writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
		"delta": map[string]any{"tool_calls": []any{map[string]any{
			"index": 0, "function": map[string]any{"arguments": string(rawArgs)},
		}}},
		"index": 0,
	}}})
	writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
		"delta": map[string]any{}, "index": 0, "finish_reason": "tool_calls",
	}}})
	_, _ = w.Write([]byte("data: [DONE]\n\n"))
}

func writeSideCallJSON(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "title", "object": "chat.completion", "created": 0, "model": "gpt-4",
		"choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": "Title"}}},
	})
}

func TestHeadlessDeadline(t *testing.T) {
	t.Run("stops a running command instead of waiting for it to finish", func(t *testing.T) {
		ctx := createTestContext(t)
		var (
			mu                   sync.Mutex
			nonStreamingRequests int
		)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			CustomHandler: func(w http.ResponseWriter, r *http.Request) {
				body := readJSONBody(r)
				if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte("not found"))
					return
				}
				if body["stream"] == false {
					mu.Lock()
					nonStreamingRequests++
					mu.Unlock()
					writeSideCallJSON(w)
					return
				}
				streamToolCallResponse(w, "Bash", map[string]any{"command": sleepForeverCommand(), "timeout": 600})
			},
		})

		started := time.Now()
		result := runCLI(t, ctx, CLIRunOptions{
			Args: []string{
				"-p", "--auto", "--request-timeout", "2",
				"--config", ctx.ConfigPath,
				"--format", "stream-json",
				"run the slow command",
			},
			Timeout: 45 * time.Second,
		})

		if elapsed := time.Since(started); elapsed >= 20*time.Second {
			t.Errorf("run took %s, want < 20s", elapsed)
		}
		if result.ExitCode != 1 {
			t.Errorf("exit code = %d, want 1", result.ExitCode)
		}
		if reason := turnEndReason(result.Stdout); reason != "request_timeout" {
			t.Errorf("turn-end reason = %q, want request_timeout", reason)
		}
		if !strings.Contains(result.Stderr, "time limit") {
			t.Errorf("stderr = %q, want it to contain \"time limit\"", result.Stderr)
		}
		// 截止之后 schema 修复与会话标题都不许再发起模型调用。
		mu.Lock()
		nonStreaming := nonStreamingRequests
		mu.Unlock()
		if nonStreaming != 0 {
			t.Errorf("non-streaming requests = %d, want 0", nonStreaming)
		}
	})

	t.Run("does not repair the answer or title the session after a truncated run", func(t *testing.T) {
		ctx := createTestContext(t)
		schemaPath := filepath.Join(ctx.TestDir, "answer.schema.json")
		if err := os.WriteFile(schemaPath, []byte(`{"type":"object","required":["field"]}`), 0o644); err != nil {
			t.Fatalf("write schema: %v", err)
		}

		var (
			mu                   sync.Mutex
			nonStreamingRequests int
		)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			CustomHandler: func(w http.ResponseWriter, r *http.Request) {
				body := readJSONBody(r)
				if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte("not found"))
					return
				}
				if body["stream"] == false {
					mu.Lock()
					nonStreamingRequests++
					mu.Unlock()
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(map[string]any{
						"id": "side", "object": "chat.completion", "created": 0, "model": "gpt-4",
						"choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": "{}"}}},
					})
					return
				}
				// 先文本后工具调用：轮次被 --max-steps 截断时手里已有部分答案，正是过去会再花两次模型调用的时刻。
				streamTextAndToolCallResponse(w, "Partial answer that is not JSON", "Bash", map[string]any{"command": "echo hi"})
			},
		})

		result := runCLI(t, ctx, CLIRunOptions{
			Args: []string{
				"-p", "--auto", "--max-steps", "1",
				"--output-schema", schemaPath,
				"--config", ctx.ConfigPath,
				"--format", "stream-json",
				"answer in a schema",
			},
			Timeout: 45 * time.Second,
		})

		if result.ExitCode != 1 {
			t.Errorf("exit code = %d, want 1", result.ExitCode)
		}
		if reason := turnEndReason(result.Stdout); reason != "max_steps" {
			t.Errorf("turn-end reason = %q, want max_steps", reason)
		}
		mu.Lock()
		nonStreaming := nonStreamingRequests
		mu.Unlock()
		if nonStreaming != 0 {
			t.Errorf("non-streaming requests = %d, want 0", nonStreaming)
		}
	})
}
