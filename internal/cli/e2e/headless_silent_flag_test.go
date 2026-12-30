// `--silent` 标志端到端测试：剥离 <think> 标签、压缩多余空行、与 --format json 组合及参数校验。
// 来源：extensions/cli/e2e/headless-silent-flag.test.ts
package e2e

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"
)

// tripleNewlinePattern 预编译：断言 --silent 下不再出现连续空行。
var tripleNewlinePattern = regexp.MustCompile(`\n\s*\n\s*\n`)

func TestHeadlessSilentFlag(t *testing.T) {
	silentRun := func(t *testing.T, ctx *CLITestContext, response string, args ...string) *CLIRunResult {
		t.Helper()
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			Response:  response,
			Streaming: boolPtr(false),
		})
		return runCLI(t, ctx, CLIRunOptions{
			Args:    append([]string{"-p", "--silent", "--config", ctx.ConfigPath}, args...),
			Timeout: 15 * time.Second,
		})
	}

	t.Run("should strip <think></think> tags from response with --silent flag", func(t *testing.T) {
		ctx := createTestContext(t)
		response := "<think>\nI need to write a shell script. Let me think about this.\nThe user wants a simple Hello World script.\n</think>\n\n#!/bin/bash\necho \"Hello World\""
		result := silentRun(t, ctx, response, "Write a shell script")

		for _, needle := range []string{"<think>", "</think>", "I need to write a shell script"} {
			if strings.Contains(result.Stdout, needle) {
				t.Errorf("stdout = %q, must not contain %q", result.Stdout, needle)
			}
		}
		for _, needle := range []string{"#!/bin/bash", `echo "Hello World"`} {
			if !strings.Contains(result.Stdout, needle) {
				t.Errorf("stdout = %q, want it to contain %q", result.Stdout, needle)
			}
		}
		if result.ExitCode != 0 {
			t.Errorf("exit code = %d, want 0", result.ExitCode)
		}
	})

	t.Run("should strip multiple <think></think> blocks with --silent flag", func(t *testing.T) {
		ctx := createTestContext(t)
		response := "<think>\nFirst thought block\n</think>\n\nSome content here\n\n<think>\nSecond thought block\nMore thinking...\n</think>\n\nFinal content"
		result := silentRun(t, ctx, response, "Test prompt")

		for _, needle := range []string{"<think>", "</think>", "First thought block", "Second thought block", "More thinking..."} {
			if strings.Contains(result.Stdout, needle) {
				t.Errorf("stdout = %q, must not contain %q", result.Stdout, needle)
			}
		}
		for _, needle := range []string{"Some content here", "Final content"} {
			if !strings.Contains(result.Stdout, needle) {
				t.Errorf("stdout = %q, want it to contain %q", result.Stdout, needle)
			}
		}
		if result.ExitCode != 0 {
			t.Errorf("exit code = %d, want 0", result.ExitCode)
		}
	})

	t.Run("should reduce excess whitespace with --silent flag", func(t *testing.T) {
		ctx := createTestContext(t)
		response := "<think>\nThis will be removed\n</think>\n\n\n\nContent with lots of whitespace\n\n\n\nMore content"
		result := silentRun(t, ctx, response, "Test prompt")

		if strings.Contains(result.Stdout, "<think>") {
			t.Errorf("stdout = %q, must not contain <think>", result.Stdout)
		}
		if strings.Contains(result.Stdout, "This will be removed") {
			t.Errorf("stdout = %q, must not contain think text", result.Stdout)
		}
		if !strings.Contains(result.Stdout, "Content with lots of whitespace") {
			t.Errorf("stdout = %q, missing content", result.Stdout)
		}
		if !strings.Contains(result.Stdout, "More content") {
			t.Errorf("stdout = %q, missing trailing content", result.Stdout)
		}
		if tripleNewlinePattern.MatchString(result.Stdout) {
			t.Errorf("stdout = %q, must not contain triple newlines", result.Stdout)
		}
		if result.ExitCode != 0 {
			t.Errorf("exit code = %d, want 0", result.ExitCode)
		}
	})

	t.Run("should work normally without --silent flag (baseline test)", func(t *testing.T) {
		ctx := createTestContext(t)
		response := "<think>\nI need to write a shell script. Let me think about this.\n</think>\n\n#!/bin/bash\necho \"Hello World\""
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			Response:  response,
			Streaming: boolPtr(false),
		})
		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", ctx.ConfigPath, "Write a shell script"},
			Timeout: 15 * time.Second,
		})
		// 不带 --silent 时标签必须原样保留。
		for _, needle := range []string{"<think>", "</think>", "I need to write a shell script", "#!/bin/bash", `echo "Hello World"`} {
			if !strings.Contains(result.Stdout, needle) {
				t.Errorf("stdout = %q, want it to contain %q", result.Stdout, needle)
			}
		}
		if result.ExitCode != 0 {
			t.Errorf("exit code = %d, want 0", result.ExitCode)
		}
	})

	t.Run("should handle response with no think tags using --silent flag", func(t *testing.T) {
		ctx := createTestContext(t)
		response := "#!/bin/bash\necho \"Hello World\"\n\nThis is a simple script."
		result := silentRun(t, ctx, response, "Write a shell script")
		for _, needle := range []string{"#!/bin/bash", `echo "Hello World"`, "This is a simple script."} {
			if !strings.Contains(result.Stdout, needle) {
				t.Errorf("stdout = %q, want it to contain %q", result.Stdout, needle)
			}
		}
		if result.ExitCode != 0 {
			t.Errorf("exit code = %d, want 0", result.ExitCode)
		}
	})

	t.Run("should fail validation when --silent is used without -p flag", func(t *testing.T) {
		ctx := createTestContext(t)
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"--silent", "Test prompt"},
			Timeout:     20 * time.Second,
			ExpectError: true,
		})
		if !strings.Contains(result.Stderr, "--silent flag can only be used with -p/--print flag") {
			t.Errorf("stderr = %q, want silent-requires-print error", result.Stderr)
		}
		if result.ExitCode != 1 {
			t.Errorf("exit code = %d, want 1", result.ExitCode)
		}
	})

	t.Run("should work with both --silent and --format json flags", func(t *testing.T) {
		ctx := createTestContext(t)
		response := "<think>\nI should respond with JSON\n</think>\n\n{\"message\": \"Hello World\", \"status\": \"success\"}"
		result := silentRun(t, ctx, response, "--format", "json", "Test prompt")

		if strings.Contains(result.Stdout, "<think>") {
			t.Errorf("stdout = %q, must not contain <think>", result.Stdout)
		}
		if strings.Contains(result.Stdout, "I should respond with JSON") {
			t.Errorf("stdout = %q, must not contain think text", result.Stdout)
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(result.Stdout)), &parsed); err != nil {
			t.Fatalf("stdout is not JSON: %v\n%s", err, result.Stdout)
		}
		if parsed["message"] != "Hello World" {
			t.Errorf("parsed.message = %v, want Hello World", parsed["message"])
		}
		if parsed["status"] != "success" {
			t.Errorf("parsed.status = %v, want success", parsed["status"])
		}
		if result.ExitCode != 0 {
			t.Errorf("exit code = %d, want 0", result.ExitCode)
		}
	})
}
