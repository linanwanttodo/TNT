// `--format stream-json` 端到端测试：事件顺序、单行多行答案、系统提示词形态与失败收尾事件。
// 来源：extensions/cli/e2e/headless-stream-json.test.ts
package e2e

import (
	"strings"
	"testing"
	"time"
)

func TestHeadlessStreamJSON(t *testing.T) {
	t.Run("emits assistant, turn-end and result events, in that order", func(t *testing.T) {
		ctx := createTestContext(t)
		const responseText = "Done: two files updated"
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			Response:  responseText,
			Streaming: boolPtr(false),
		})

		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--format", "stream-json", "--config", ctx.ConfigPath, "Test prompt"},
			Timeout: 15 * time.Second,
		})
		if result.ExitCode != 0 {
			t.Fatalf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}
		events := parseEventsStrict(t, result.Stdout)
		var types []string
		for _, event := range events {
			types = append(types, event["type"].(string))
		}
		if strings.Join(types, ",") != "assistant,turn-end,result" {
			t.Fatalf("event types = %v, want [assistant turn-end result]", types)
		}
		if events[0]["content"] != responseText {
			t.Errorf("assistant content = %v, want %q", events[0]["content"], responseText)
		}
		if events[1]["reason"] != "no_tool_calls" {
			t.Errorf("turn-end reason = %v, want no_tool_calls", events[1]["reason"])
		}
		if events[2]["subtype"] != "success" {
			t.Errorf("result subtype = %v, want success", events[2]["subtype"])
		}
		if events[2]["content"] != responseText {
			t.Errorf("result content = %v, want %q", events[2]["content"], responseText)
		}
		usage, _ := events[2]["usage"].(map[string]any)
		if _, ok := usage["totalCost"].(float64); !ok {
			t.Errorf("usage.totalCost = %v, want number", usage["totalCost"])
		}
		if _, ok := usage["promptTokens"].(float64); !ok {
			t.Errorf("usage.promptTokens = %v, want number", usage["promptTokens"])
		}
	})

	t.Run("keeps a multi-line answer inside a single JSON line", func(t *testing.T) {
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			Response:  "line one\nline two",
			Streaming: boolPtr(false),
		})
		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--format", "stream-json", "--config", ctx.ConfigPath, "Test prompt"},
			Timeout: 15 * time.Second,
		})
		if result.ExitCode != 0 {
			t.Fatalf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}
		events := parseEventsStrict(t, result.Stdout)
		var assistant map[string]any
		for _, event := range events {
			if event["type"] == "assistant" {
				assistant = event
				break
			}
		}
		if assistant == nil {
			t.Fatal("no assistant event")
		}
		if assistant["content"] != "line one\nline two" {
			t.Errorf("assistant content = %v", assistant["content"])
		}
	})

	t.Run("does not ask the model for a JSON-shaped answer", func(t *testing.T) {
		ctx := createTestContext(t)
		mockServer := setupMockLLMTest(t, ctx, MockLLMServerOptions{Response: "plain text answer"})
		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--format", "stream-json", "--config", ctx.ConfigPath, "Hello"},
			Timeout: 15 * time.Second,
		})
		if result.ExitCode != 0 {
			t.Fatalf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}
		var systemContent string
		for _, message := range requestMessages(mockServer.requestBody(0)) {
			if message["role"] == "system" {
				systemContent = messageContent(message)
				break
			}
		}
		if strings.Contains(systemContent, "JSON output mode") {
			t.Errorf("system message unexpectedly has JSON output mode: %q", systemContent)
		}
		if !strings.Contains(systemContent, "headless mode") {
			t.Errorf("system message missing \"headless mode\": %q", systemContent)
		}
	})

	t.Run("ends the stream with an error result when the run fails", func(t *testing.T) {
		ctx := createTestContext(t)
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"-p", "--format", "stream-json", "--config", "/nonexistent/config.json", "Test prompt"},
			Timeout:     10 * time.Second,
			ExpectError: true,
		})
		if result.ExitCode != 1 {
			t.Errorf("exit code = %d, want 1", result.ExitCode)
		}
		events := parseEventsStrict(t, result.Stdout)
		if len(events) == 0 {
			t.Fatalf("no events: %q", result.Stdout)
		}
		last := events[len(events)-1]
		if last["type"] != "result" {
			t.Errorf("last event type = %v, want result", last["type"])
		}
		if last["subtype"] != "error" {
			t.Errorf("last event subtype = %v, want error", last["subtype"])
		}
		if _, ok := last["error"].(string); !ok {
			t.Errorf("last event error = %v, want string", last["error"])
		}
	})
}
