// headless `--output-schema` 端到端测试：schema 下发、校验失败一次修复、仍失败则报错、不支持的关键字前置拒绝。
// 来源：extensions/cli/e2e/headless-output-schema.test.ts
package e2e

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

const outputSchemaJSON = `{"type":"object","properties":{"name":{"type":"string"}},"required":["name"],"additionalProperties":false}`

func TestHeadlessOutputSchema(t *testing.T) {
	startScriptedServer := func(t *testing.T, ctx *CLITestContext, turn, repair string) (*MockLLMServer, func() []string) {
		t.Helper()
		var (
			mu       sync.Mutex
			requests []string
		)
		server := createMockLLMServer(t, MockLLMServerOptions{
			CustomHandler: func(w http.ResponseWriter, r *http.Request) {
				raw := readRawBody(r)
				mu.Lock()
				requests = append(requests, raw)
				mu.Unlock()
				var parsed map[string]any
				_ = json.Unmarshal([]byte(raw), &parsed)
				isRepair := strings.Contains(raw, "Response to fix")
				content := ""
				switch {
				case isRepair:
					content = repair
				case r.URL.Path == "/chat/completions" && parsed["stream"] == true:
					content = turn
				default:
					content = "Session Title"
				}
				if parsed["stream"] == true {
					streamHead(w)
					writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{"content": content}, "index": 0,
					}}})
					_, _ = w.Write([]byte("data: [DONE]\n\n"))
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id": "mock", "object": "chat.completion", "created": 0, "model": "test-model",
					"choices": []any{map[string]any{
						"index":         0,
						"message":       map[string]any{"role": "assistant", "content": content},
						"finish_reason": "stop",
					}},
					"usage": map[string]any{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2},
				})
			},
		})
		configPath := filepath.Join(ctx.TestDir, "test-config.yaml")
		writeFileT(t, configPath, createMockLLMConfig(server, ""))
		ctx.ConfigPath = configPath
		writeOnboardingFlag(t, ctx.TestDir)
		return server, func() []string {
			mu.Lock()
			defer mu.Unlock()
			return append([]string(nil), requests...)
		}
	}

	writeSchema := func(t *testing.T, ctx *CLITestContext, schema string) string {
		t.Helper()
		schemaPath := filepath.Join(ctx.TestDir, "output-schema.json")
		writeFileT(t, schemaPath, schema)
		return schemaPath
	}

	run := func(t *testing.T, ctx *CLITestContext, schemaPath string) *CLIRunResult {
		t.Helper()
		return runCLI(t, ctx, CLIRunOptions{
			Args: []string{
				"-p", "--format", "json", "--output-schema", schemaPath,
				"--config", ctx.ConfigPath, "Test prompt",
			},
			Timeout:     15 * time.Second,
			ExpectError: true,
		})
	}

	t.Run("sends the schema with the prompt and accepts a matching answer", func(t *testing.T) {
		ctx := createTestContext(t)
		_, requests := startScriptedServer(t, ctx, `{"name": "ok"}`, "")
		schemaPath := writeSchema(t, ctx, outputSchemaJSON)

		result := run(t, ctx, schemaPath)
		if result.ExitCode != 0 {
			t.Fatalf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(result.Stdout)), &parsed); err != nil {
			t.Fatalf("stdout is not JSON: %v\n%s", err, result.Stdout)
		}
		if !reflect.DeepEqual(parsed, map[string]any{"name": "ok"}) {
			t.Errorf("parsed = %#v, want {name: ok}", parsed)
		}
		var turnRequest string
		for _, body := range requests() {
			if !strings.Contains(body, `"stream":false`) {
				turnRequest = body
				break
			}
		}
		// 约束确实下发给了模型（schema 序列化在 body 里，引号被转义）。
		if !strings.Contains(turnRequest, "conforms to this JSON Schema") {
			t.Errorf("turn request missing schema instruction: %s", turnRequest)
		}
		if !strings.Contains(turnRequest, `\"name\"`) {
			t.Errorf("turn request missing schema property: %s", turnRequest)
		}
		for _, body := range requests() {
			if strings.Contains(body, "Response to fix") {
				t.Errorf("unexpected repair request: %s", body)
			}
		}
	})

	t.Run("asks for one repair when the answer does not match", func(t *testing.T) {
		ctx := createTestContext(t)
		_, requests := startScriptedServer(t, ctx, `{"name": 42}`, `{"name": "ok"}`)
		schemaPath := writeSchema(t, ctx, outputSchemaJSON)

		result := run(t, ctx, schemaPath)
		if result.ExitCode != 0 {
			t.Fatalf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(result.Stdout)), &parsed); err != nil {
			t.Fatalf("stdout is not JSON: %v\n%s", err, result.Stdout)
		}
		if !reflect.DeepEqual(parsed, map[string]any{"name": "ok"}) {
			t.Errorf("parsed = %#v, want {name: ok}", parsed)
		}
		var repairs []string
		for _, body := range requests() {
			if strings.Contains(body, "Response to fix") {
				repairs = append(repairs, body)
			}
		}
		if len(repairs) != 1 {
			t.Fatalf("repair requests = %d, want 1", len(repairs))
		}
		if !strings.Contains(repairs[0], "$.name: expected string, got number") {
			t.Errorf("repair request missing validation error: %s", repairs[0])
		}
	})

	t.Run("fails the run when the repaired answer still does not match", func(t *testing.T) {
		ctx := createTestContext(t)
		startScriptedServer(t, ctx, `{"name": 1}`, `{"name": 2}`)
		schemaPath := writeSchema(t, ctx, outputSchemaJSON)

		result := run(t, ctx, schemaPath)
		if result.ExitCode != 1 {
			t.Errorf("exit code = %d, want 1", result.ExitCode)
		}
		if !strings.Contains(result.Stderr, "does not match --output-schema after one repair attempt") {
			t.Errorf("stderr = %q, want repair failure", result.Stderr)
		}
		if !strings.Contains(result.Stderr, "$.name: expected string, got number") {
			t.Errorf("stderr = %q, want validation error", result.Stderr)
		}
	})

	t.Run("refuses an unsupported schema keyword before any request", func(t *testing.T) {
		ctx := createTestContext(t)
		_, requests := startScriptedServer(t, ctx, `{"name": "ok"}`, "")
		schemaPath := writeSchema(t, ctx, `{"oneOf":[{"type":"string"},{"type":"number"}]}`)

		result := run(t, ctx, schemaPath)
		if result.ExitCode != 1 {
			t.Errorf("exit code = %d, want 1", result.ExitCode)
		}
		if !strings.Contains(result.Stderr, `\"oneOf\" is not supported`) {
			t.Errorf("stderr = %q, want unsupported keyword message", result.Stderr)
		}
		if got := requests(); len(got) != 0 {
			t.Errorf("requests = %d, want 0", len(got))
		}
	})
}

func readRawBody(r *http.Request) string {
	if r.Body == nil {
		return ""
	}
	raw, _ := io.ReadAll(r.Body)
	return string(raw)
}
