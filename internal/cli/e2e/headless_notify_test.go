// headless 完成时的 notify 命令端到端测试。
// 来源：extensions/cli/e2e/headless-notify.test.ts
package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeNotifySetting(t *testing.T, ctx *CLITestContext, notify any) {
	t.Helper()
	settingsDir := filepath.Join(ctx.TestDir, ".tnt")
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatalf("mkdir settings dir: %v", err)
	}
	raw, _ := json.Marshal(map[string]any{"notify": notify})
	writeFileT(t, filepath.Join(settingsDir, "settings.json"), string(raw))
}

func TestHeadlessNotify(t *testing.T) {
	t.Run("runs the configured command with the payload as the final argument", func(t *testing.T) {
		ctx := createTestContext(t)
		outPath := filepath.Join(ctx.TestDir, "notify.json")
		// sh -c script name payload：payload 落在 $1，符合约定。
		writeNotifySetting(t, ctx, []any{"sh", "-c", fmt.Sprintf(`printf '%%s' "$1" > '%s'`, outPath), "notify"})
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			Response:  "Answer ready",
			Streaming: boolPtr(false),
		})

		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", ctx.ConfigPath, "Test prompt"},
			Timeout: 15 * time.Second,
		})
		if result.ExitCode != 0 {
			t.Fatalf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}
		raw, err := os.ReadFile(outPath)
		if err != nil {
			t.Fatalf("read notify payload: %v", err)
		}
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatalf("payload is not JSON: %v\n%s", err, raw)
		}
		if payload["type"] != "agent-turn-complete" {
			t.Errorf("payload.type = %v, want agent-turn-complete", payload["type"])
		}
		if message, ok := payload["lastAssistantMessage"].(string); !ok || !strings.Contains(message, "Answer ready") {
			t.Errorf("payload.lastAssistantMessage = %v, want it to contain \"Answer ready\"", payload["lastAssistantMessage"])
		}
		if _, ok := payload["sessionId"].(string); !ok {
			t.Errorf("payload.sessionId = %v, want string", payload["sessionId"])
		}
	})

	t.Run("does not fail the run when the notify command cannot start", func(t *testing.T) {
		ctx := createTestContext(t)
		writeNotifySetting(t, ctx, []any{"definitely-not-a-real-binary-xyz"})
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			Response:  "Still fine",
			Streaming: boolPtr(false),
		})

		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", ctx.ConfigPath, "Test prompt"},
			Timeout: 15 * time.Second,
		})
		if result.ExitCode != 0 {
			t.Errorf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}
		if !strings.Contains(result.Stdout, "Still fine") {
			t.Errorf("stdout = %q, want it to contain \"Still fine\"", result.Stdout)
		}
	})
}
