// 只有工具调用的有界轮次：轮次被截断且没有任何文本输出，退出码非零。
// 来源：extensions/cli/e2e/headless-tool-calls.test.ts
package e2e

import (
	"net/http"
	"testing"
	"time"
)

func TestHeadlessToolCalls(t *testing.T) {
	ctx := createTestContext(t)
	setupMockLLMTest(t, ctx, MockLLMServerOptions{
		CustomHandler: func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte("Not found"))
				return
			}
			streamHead(w)
			// 只发工具调用，没有任何文本内容。
			writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
				"delta": map[string]any{"tool_calls": []any{map[string]any{
					"index": 0, "id": "call_123", "type": "function",
					"function": map[string]any{"name": "search_code"},
				}}},
				"index": 0,
			}}})
			writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
				"delta": map[string]any{"tool_calls": []any{map[string]any{
					"index": 0, "function": map[string]any{"arguments": `{"pattern":"createTestContext"}`},
				}}},
				"index": 0,
			}}})
			writeSSEChunk(w, map[string]any{"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 20}})
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		},
	})

	result := runCLI(t, ctx, CLIRunOptions{
		Args:    []string{"--max-steps", "1", "-p", "--config", ctx.ConfigPath, "Test with tool calls"},
		Timeout: 30 * time.Second,
	})

	// 轮次被截断前没有任何回答，所以什么都不打印——而被截断的运行就是失败的运行。
	if result.Stdout != "" {
		t.Errorf("stdout = %q, want empty", result.Stdout)
	}
	if result.ExitCode != 1 {
		t.Errorf("exit code = %d, want 1", result.ExitCode)
	}
}
