// headless 生命周期 hook 端到端测试：SessionStart/UserPromptSubmit/Stop/SessionEnd 的触发、阻断与上下文注入。
// 来源：extensions/cli/e2e/headless-hooks.test.ts
package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func loggedEvents(log string) []string {
	var out []string
	normalized := strings.ReplaceAll(log, "\r\n", "\n")
	for _, line := range strings.Split(normalized, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func plantPlugin(t *testing.T, ctx *CLITestContext, hooks map[string]any) {
	t.Helper()
	root := filepath.Join(ctx.TestDir, "plugins", "cache", "local", "lifecycle", "1.0.0")
	if err := os.MkdirAll(filepath.Join(root, ".claude-plugin"), 0o755); err != nil {
		t.Fatalf("mkdir plugin: %v", err)
	}
	writeFileT(t, filepath.Join(root, ".claude-plugin", "plugin.json"), `{"name":"lifecycle"}`)
	if err := os.MkdirAll(filepath.Join(root, "hooks"), 0o755); err != nil {
		t.Fatalf("mkdir hooks: %v", err)
	}
	hooksJSON, _ := json.Marshal(map[string]any{"hooks": hooks})
	writeFileT(t, filepath.Join(root, "hooks", "hooks.json"), string(hooksJSON))
}

func TestHeadlessHooks(t *testing.T) {
	t.Run("fires the lifecycle hooks around a headless run", func(t *testing.T) {
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{Response: "Hello there."})
		logPath := filepath.Join(ctx.TestDir, "lifecycle.log")

		eventHooks := map[string]any{
			"SessionStart":     appendHookEntry(logPath, "SessionStart"),
			"UserPromptSubmit": appendHookEntry(logPath, "UserPromptSubmit"),
			"Stop":             appendHookEntry(logPath, "Stop"),
			"SessionEnd":       appendHookEntry(logPath, "SessionEnd"),
		}
		plantPlugin(t, ctx, eventHooks)

		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", ctx.ConfigPath, "hi"},
			Env:     map[string]string{"TNT_PLUGINS_DIR": filepath.Join(ctx.TestDir, "plugins")},
			Timeout: 15 * time.Second,
		})
		if result.ExitCode != 0 {
			t.Fatalf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}
		log, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatalf("read lifecycle log: %v", err)
		}
		got := loggedEvents(string(log))
		want := []string{"SessionStart", "UserPromptSubmit", "Stop", "SessionEnd"}
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("logged events = %v, want %v", got, want)
		}
	})

	t.Run("lets a UserPromptSubmit hook block the run", func(t *testing.T) {
		ctx := createTestContext(t)
		fixtures := newHookFixtures(t, ctx.TestDir)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{Response: "Hello there."})
		logPath := filepath.Join(ctx.TestDir, "lifecycle.log")

		hooks := map[string]any{
			"SessionStart": appendHookEntry(logPath, "SessionStart"),
			"SessionEnd":   appendHookEntry(logPath, "SessionEnd"),
			"UserPromptSubmit": []any{map[string]any{
				"matcher": "*",
				"hooks": []any{map[string]any{
					"type":    "command",
					"command": fixtures.fail(t, "tnt-blocked prompt", 2),
				}},
			}},
		}
		plantPlugin(t, ctx, hooks)

		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", ctx.ConfigPath, "hi"},
			Env:     map[string]string{"TNT_PLUGINS_DIR": filepath.Join(ctx.TestDir, "plugins")},
			Timeout: 15 * time.Second,
		})
		if result.ExitCode != 1 {
			t.Errorf("exit code = %d, want 1", result.ExitCode)
		}
		if !strings.Contains(result.Stderr, "tnt-blocked prompt") {
			t.Errorf("stderr = %q, want it to contain \"tnt-blocked prompt\"", result.Stderr)
		}
		log, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatalf("read lifecycle log: %v", err)
		}
		// 阻断的 handler 接管了 UserPromptSubmit，轮次没有执行，只会留下会话边界；会话仍要正常结束。
		got := loggedEvents(string(log))
		want := []string{"SessionStart", "SessionEnd"}
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("logged events = %v, want %v", got, want)
		}
	})

	t.Run("carries a SessionStart note into the request and names a readable transcript", func(t *testing.T) {
		ctx := createTestContext(t)
		mockServer := setupMockLLMTest(t, ctx, MockLLMServerOptions{Response: "Hello there."})

		transcriptRecord := filepath.Join(ctx.TestDir, "transcript-seen.txt")
		scriptPath := filepath.Join(ctx.TestDir, "sessionStartHook.cjs")
		script := strings.Join([]string{
			`let data = "";`,
			`process.stdin.on("data", (chunk) => (data += chunk));`,
			`process.stdin.on("end", () => {`,
			`  const input = JSON.parse(data || "{}");`,
			fmt.Sprintf(`  require("fs").writeFileSync(%q, input.transcript_path ?? "");`, transcriptRecord),
			`  console.log("always answer in one word");`,
			`});`,
		}, "\n")
		writeFileT(t, scriptPath, script)
		plantPlugin(t, ctx, map[string]any{
			"SessionStart": []any{map[string]any{
				"matcher": "*",
				"hooks": []any{map[string]any{
					"type":    "command",
					"command": fmt.Sprintf(`node "%s"`, scriptPath),
				}},
			}},
		})

		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", ctx.ConfigPath, "hi"},
			Env:     map[string]string{"TNT_PLUGINS_DIR": filepath.Join(ctx.TestDir, "plugins")},
			Timeout: 15 * time.Second,
		})
		if result.ExitCode != 0 {
			t.Fatalf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}
		if len(mockServer.Requests) == 0 {
			t.Fatal("no requests recorded")
		}
		userMessage := findUserMessage(mockServer.requestBody(0))
		if userMessage == nil {
			t.Fatal("no user message in first request")
		}
		rawContent, _ := json.Marshal(userMessage["content"])
		if !strings.Contains(string(rawContent), "always answer in one word") {
			t.Errorf("user message content = %s, want SessionStart note", rawContent)
		}

		// hook 拿到的 transcript 路径指向真实存在的会话文件。
		seenBytes, err := os.ReadFile(transcriptRecord)
		if err != nil {
			t.Fatalf("read transcript record: %v", err)
		}
		seen := strings.TrimSpace(string(seenBytes))
		if !regexp.MustCompile(`\.jsonl$`).MatchString(seen) {
			t.Errorf("transcript path = %q, want .jsonl suffix", seen)
		}
		if _, err := os.Stat(seen); err != nil {
			t.Errorf("transcript file %q is not accessible: %v", seen, err)
		}
	})
}

func appendHookEntry(logPath, event string) []any {
	return []any{map[string]any{
		"matcher": "*",
		"hooks": []any{map[string]any{
			"type":    "command",
			"command": fmt.Sprintf(`echo %s >> "%s"`, event, logPath),
		}},
	}}
}
