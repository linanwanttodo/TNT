// headless 基础行为端到端测试：非法配置、缺提示词、管道输入与参数组合。
// 来源：extensions/cli/e2e/headless-simple.test.ts
package e2e

import (
	"strings"
	"testing"
)

func headlessSimpleConfig() string {
	return `name: Test Assistant
version: 1.0.0
schema: v1
models:
  - name: gpt-4
    model: gpt-4
    provider: openai
` + fixtureApiKeyLine("    ", fixtureKey("default")) + `
    roles:
      - chat`
}

func TestHeadlessSimple(t *testing.T) {
	testEnv := map[string]string{"OPENAI_API_KEY": fixtureKey("env")}

	// 原 TS 里三个 it.skip 空壳（-p 应答、流式、最小配置）已由
	// headless-mock-llm 与 cache-prefix-stability 覆盖，这里不再保留无断言的 skip。
	t.Run("should fail gracefully when config is invalid", func(t *testing.T) {
		ctx := createTestContext(t)
		createTestConfig(t, ctx, "invalid: yaml\nno models here")
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"-p", "--config", ctx.ConfigPath, "Test"},
			ExpectError: true,
		})
		if result.ExitCode == 0 {
			t.Errorf("exit code = 0, want non-zero")
		}
	})

	t.Run("should handle missing prompt in headless mode", func(t *testing.T) {
		ctx := createTestContext(t)
		createTestConfig(t, ctx, headlessSimpleConfig())
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"-p", "--config", ctx.ConfigPath},
			Env:         testEnv,
			ExpectError: true,
		})
		if result.ExitCode == 0 {
			t.Errorf("exit code = 0, want non-zero")
		}
	})

	t.Run("should accept piped input with -p flag", func(t *testing.T) {
		ctx := createTestContext(t)
		createTestConfig(t, ctx, headlessSimpleConfig())
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"-p", "--config", ctx.ConfigPath},
			Env:         testEnv,
			Input:       "Hello from piped input",
			ExpectError: true,
		})
		if strings.Contains(result.Stderr, "You:") || strings.Contains(result.Stdout, "You:") {
			t.Errorf("output shows TUI prompt: stdout=%q stderr=%q", result.Stdout, result.Stderr)
		}
		if result.ExitCode == 0 {
			t.Errorf("exit code = 0, want non-zero")
		}
	})

	t.Run("should combine piped input with prompt argument", func(t *testing.T) {
		skipWithoutOpenAIKey(t)
		ctx := createTestContext(t)
		createTestConfig(t, ctx, headlessSimpleConfig())
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"-p", "--config", ctx.ConfigPath, "Command line argument"},
			Env:         testEnv,
			Input:       "Piped input to be combined",
			ExpectError: true,
		})
		if strings.Contains(result.Stderr, "You:") || strings.Contains(result.Stdout, "You:") {
			t.Errorf("output shows TUI prompt: stdout=%q stderr=%q", result.Stdout, result.Stderr)
		}
		if result.ExitCode == 0 {
			t.Errorf("exit code = 0, want non-zero")
		}
	})

	t.Run("should work with only prompt argument", func(t *testing.T) {
		skipWithoutOpenAIKey(t)
		ctx := createTestContext(t)
		createTestConfig(t, ctx, headlessSimpleConfig())
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"-p", "--config", ctx.ConfigPath, "Only command line argument"},
			Env:         testEnv,
			ExpectError: true,
		})
		if strings.Contains(result.Stderr, "You:") || strings.Contains(result.Stdout, "You:") {
			t.Errorf("output shows TUI prompt: stdout=%q stderr=%q", result.Stdout, result.Stderr)
		}
		if result.ExitCode == 0 {
			t.Errorf("exit code = 0, want non-zero")
		}
	})
}
