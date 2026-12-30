// 只带 usage、没有 choices 的流式分片也必须计入用量并写进会话。
// 来源：extensions/cli/e2e/headless-usage-only-chunk.test.ts
package e2e

import (
	"testing"
	"time"
)

func numericField(t *testing.T, value any, what string) float64 {
	t.Helper()
	number, ok := value.(float64)
	if !ok {
		t.Fatalf("%s = %#v, want number", what, value)
	}
	return number
}

func TestHeadlessUsageOnlyChunk(t *testing.T) {
	ctx := createTestContext(t)
	setupMockLLMTest(t, ctx, MockLLMServerOptions{
		Response: "counted response",
		Usage: map[string]any{
			"prompt_tokens":     4321,
			"completion_tokens": 87,
			"total_tokens":      4408,
		},
	})

	result := runCLI(t, ctx, CLIRunOptions{
		Args:    []string{"-p", "--config", ctx.ConfigPath, "Hi"},
		Timeout: 20 * time.Second,
	})

	if result.Stderr != "" {
		t.Errorf("stderr = %q, want empty", result.Stderr)
	}
	if result.ExitCode != 0 {
		t.Errorf("exit code = %d, want 0", result.ExitCode)
	}

	session := readSession(ctx)
	if session == nil {
		t.Fatal("no session transcript found")
	}
	if session.SessionID == "" {
		t.Fatal("session.SessionID is empty")
	}
	var assistant map[string]any
	for _, entry := range session.History {
		if message, ok := entry["message"].(map[string]any); ok && message["role"] == "assistant" {
			assistant = message
			break
		}
	}
	if assistant == nil {
		t.Fatal("no assistant message in session history")
	}
	usage, _ := assistant["usage"].(map[string]any)
	if got := numericField(t, usage["prompt_tokens"], "assistant usage.prompt_tokens"); got != 4321 {
		t.Errorf("assistant prompt_tokens = %v, want 4321", got)
	}
	if got := numericField(t, usage["completion_tokens"], "assistant usage.completion_tokens"); got != 87 {
		t.Errorf("assistant completion_tokens = %v, want 87", got)
	}
	if got := numericField(t, session.Usage["promptTokens"], "session usage.promptTokens"); got != 4321 {
		t.Errorf("session promptTokens = %v, want 4321", got)
	}
	if got := numericField(t, session.Usage["completionTokens"], "session usage.completionTokens"); got != 87 {
		t.Errorf("session completionTokens = %v, want 87", got)
	}
}
