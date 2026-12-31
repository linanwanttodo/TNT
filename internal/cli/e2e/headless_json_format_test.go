// `--format json` 端到端测试：合法 JSON 原样输出、非 JSON 包装、系统提示词要求、参数校验。
// 来源：extensions/cli/e2e/headless-json-format.test.ts
package e2e

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestHeadlessJSONFormat(t *testing.T) {
	t.Run("should output valid JSON when LLM returns valid JSON", func(t *testing.T) {
		ctx := createTestContext(t)
		validJSONResponse := map[string]any{
			"response": "This is a JSON response",
			"status":   "success",
			"files":    []any{"test.ts"},
		}
		raw, _ := json.Marshal(validJSONResponse)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			Response:  string(raw),
			Streaming: boolPtr(false),
		})

		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--format", "json", "--config", ctx.ConfigPath, "Test prompt"},
			Timeout: 15 * time.Second,
		})
		if result.ExitCode != 0 {
			t.Fatalf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(result.Stdout)), &parsed); err != nil {
			t.Fatalf("stdout is not JSON: %v\n%s", err, result.Stdout)
		}
		if !reflect.DeepEqual(parsed, validJSONResponse) {
			t.Errorf("parsed = %#v, want %#v", parsed, validJSONResponse)
		}
	})

	t.Run("should wrap non-JSON response in JSON object", func(t *testing.T) {
		ctx := createTestContext(t)
		const nonJSONResponse = "This is just plain text response"
		setupMockLLMTest(t, ctx, MockLLMServerOptions{Response: nonJSONResponse})

		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--format", "json", "--config", ctx.ConfigPath, "Test prompt"},
			Timeout: 15 * time.Second,
		})
		var parsed map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(result.Stdout)), &parsed); err != nil {
			t.Fatalf("stdout is not JSON: %v\n%s", err, result.Stdout)
		}
		if parsed["response"] != nonJSONResponse {
			t.Errorf("parsed.response = %#v, want %q", parsed["response"], nonJSONResponse)
		}
		if parsed["status"] != "success" {
			t.Errorf("parsed.status = %#v, want success", parsed["status"])
		}
		if parsed["note"] != "Response was not valid JSON, so it was wrapped in a JSON object" {
			t.Errorf("parsed.note = %#v", parsed["note"])
		}
		if result.ExitCode != 0 {
			t.Errorf("exit code = %d, want 0", result.ExitCode)
		}
	})

	t.Run("should include JSON formatting instructions in system message", func(t *testing.T) {
		ctx := createTestContext(t)
		mockServer := setupMockLLMTest(t, ctx, MockLLMServerOptions{
			Response: `{"response": "I understand JSON format"}`,
		})

		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--format", "json", "--config", ctx.ConfigPath, "Hello"},
			Timeout: 15 * time.Second,
		})
		if result.ExitCode != 0 {
			t.Fatalf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}
		// 提示词请求 + 新会话标题请求。
		if len(mockServer.Requests) != 2 {
			t.Errorf("requests = %d, want 2", len(mockServer.Requests))
		}
		var systemContent string
		for _, message := range requestMessages(mockServer.requestBody(0)) {
			if message["role"] == "system" {
				systemContent = messageContent(message)
				break
			}
		}
		if !strings.Contains(systemContent, "JSON output mode") {
			t.Errorf("system message missing \"JSON output mode\": %q", systemContent)
		}
		if !strings.Contains(systemContent, "valid JSON that can be parsed by JSON.parse()") {
			t.Errorf("system message missing JSON instruction: %q", systemContent)
		}
	})

	t.Run("should fail validation when --format is used without -p flag", func(t *testing.T) {
		ctx := createTestContext(t)
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"--format", "json", "Test prompt"},
			Timeout:     20 * time.Second,
			ExpectError: true,
		})
		if !strings.Contains(result.Stderr, "--format flag can only be used with -p/--print flag") {
			t.Errorf("stderr = %q, want format-requires-print error", result.Stderr)
		}
		if result.ExitCode != 1 {
			t.Errorf("exit code = %d, want 1", result.ExitCode)
		}
	})

	t.Run("should fail validation with invalid format value", func(t *testing.T) {
		ctx := createTestContext(t)
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"-p", "--format", "xml", "Test prompt"},
			Timeout:     20 * time.Second,
			ExpectError: true,
		})
		if !strings.Contains(result.Stderr, `Unsupported --format "xml". Expected one of: json, stream-json, agent`) {
			t.Errorf("stderr = %q, want unsupported format error", result.Stderr)
		}
		if result.ExitCode != 1 {
			t.Errorf("exit code = %d, want 1", result.ExitCode)
		}
	})
}
