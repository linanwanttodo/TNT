// headless 权限场景端到端测试：--auto 与 --allow Write 下工具调用被放行并正常结束轮次。
// 来源：extensions/cli/e2e/headless-permission-error.test.ts
package e2e

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// writeToolHandler 第一次应答发 Write 工具调用，之后的应答收尾；避免每轮重复请求直到步数上限。
func writeToolHandler(requests *int) func(w http.ResponseWriter, r *http.Request) {
	var mu sync.Mutex
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("Not found"))
			return
		}
		mu.Lock()
		*requests++
		current := *requests
		mu.Unlock()

		streamHead(w)
		if current > 1 {
			writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
				"delta": map[string]any{"content": "Created test.txt."}, "index": 0,
			}}})
			writeSSEChunk(w, map[string]any{"usage": map[string]any{"prompt_tokens": 5, "completion_tokens": 5}})
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
			return
		}
		writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
			"delta": map[string]any{"tool_calls": []any{map[string]any{
				"index": 0, "id": "call_write", "type": "function",
				"function": map[string]any{"name": "Write"},
			}}},
			"index": 0,
		}}})
		writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
			"delta": map[string]any{"tool_calls": []any{map[string]any{
				"index": 0, "function": map[string]any{"arguments": `{"filepath":"test.txt","content":"hello"}`},
			}}},
			"index": 0,
		}}})
		writeSSEChunk(w, map[string]any{"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 20}})
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}
}

func TestHeadlessPermissionErrors(t *testing.T) {
	t.Run("should succeed with --auto flag when tool requires permission", func(t *testing.T) {
		ctx := createTestContext(t)
		requests := 0
		setupMockLLMTest(t, ctx, MockLLMServerOptions{CustomHandler: writeToolHandler(&requests)})

		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--auto", "--config", ctx.ConfigPath, "Create a file test.txt"},
			Timeout: 30 * time.Second,
		})
		if result.ExitCode != 0 {
			t.Errorf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}
		if strings.Contains(result.Stderr, "requires permission") {
			t.Errorf("stderr = %q, must not mention permission requirement", result.Stderr)
		}
		if !strings.Contains(result.Stdout, "Created test.txt.") {
			t.Errorf("stdout = %q, want \"Created test.txt.\"", result.Stdout)
		}
		if strings.Contains(result.Stdout+result.Stderr, "step limit") {
			t.Errorf("output mentions step limit: %q%q", result.Stdout, result.Stderr)
		}
	})

	t.Run("should succeed with --allow flag for specific tool", func(t *testing.T) {
		ctx := createTestContext(t)
		requests := 0
		setupMockLLMTest(t, ctx, MockLLMServerOptions{CustomHandler: writeToolHandler(&requests)})

		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--allow", "Write", "--config", ctx.ConfigPath, "Create a file test.txt"},
			Timeout: 30 * time.Second,
		})
		if result.ExitCode != 0 {
			t.Errorf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}
		if strings.Contains(result.Stderr, "requires permission") {
			t.Errorf("stderr = %q, must not mention permission requirement", result.Stderr)
		}
		if !strings.Contains(result.Stdout, "Created test.txt.") {
			t.Errorf("stdout = %q, want \"Created test.txt.\"", result.Stdout)
		}
		if strings.Contains(result.Stdout+result.Stderr, "step limit") {
			t.Errorf("output mentions step limit: %q%q", result.Stdout, result.Stderr)
		}
	})
}
