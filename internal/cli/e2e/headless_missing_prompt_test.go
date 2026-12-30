// headless 缺少提示词时的报错与各提示词来源（参数、stdin、--agent）的优先级。
// 来源：extensions/cli/e2e/headless-missing-prompt.test.ts
package e2e

import (
	"strings"
	"testing"
	"time"
)

func missingPromptConfig() string {
	return `name: Test Assistant
version: 1.0.0
schema: v1
models:
  - name: gpt-4
    model: gpt-4
    provider: openai
    contextLength: 128000
` + fixtureApiKeyLine("    ", fixtureKey("default")) + `
    roles:
      - chat`
}

func TestHeadlessMissingPrompt(t *testing.T) {
	env := map[string]string{"OPENAI_API_KEY": fixtureKey("env")}

	t.Run("should exit with helpful error message when no prompt is provided with -p flag", func(t *testing.T) {
		ctx := createTestContext(t)
		createTestConfig(t, ctx, missingPromptConfig())
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"-p", "--config", ctx.ConfigPath},
			Env:         env,
			ExpectError: true,
			Timeout:     20 * time.Second,
		})
		if result.ExitCode != 1 {
			t.Errorf("exit code = %d, want 1", result.ExitCode)
		}
		output := result.Stderr + result.Stdout
		for _, needle := range []string{
			"A prompt is required when using the -p/--print flag",
			`tnt -p "please review my current git diff"`,
			`echo "hello" | tnt -p`,
			`tnt -p "analyze the code in src/"`,
		} {
			if !strings.Contains(output, needle) {
				t.Errorf("output missing %q: %q", needle, output)
			}
		}
	})

	t.Run("should work correctly when prompt is provided with -p flag", func(t *testing.T) {
		skipWithoutOpenAIKey(t)
		ctx := createTestContext(t)
		createTestConfig(t, ctx, missingPromptConfig())
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"-p", "--config", ctx.ConfigPath, "Hello assistant"},
			Env:         env,
			ExpectError: true,
			Timeout:     20 * time.Second,
		})
		if result.ExitCode == 0 {
			t.Errorf("exit code = 0, want non-zero")
		}
		output := result.Stderr + result.Stdout
		if !strings.Contains(output, "Incorrect API key") {
			t.Errorf("output missing \"Incorrect API key\": %q", output)
		}
		if strings.Contains(output, "A prompt is required when using the -p/--print flag") {
			t.Errorf("output unexpectedly shows prompt-required error: %q", output)
		}
	})

	t.Run("should work correctly when prompt is provided via stdin with -p flag", func(t *testing.T) {
		// 测试环境下 stdin 读取被禁用（防挂起），所以这里验证的是缺提示词错误。
		ctx := createTestContext(t)
		createTestConfig(t, ctx, missingPromptConfig())
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"-p", "--config", ctx.ConfigPath},
			Env:         env,
			Input:       "Hello from stdin",
			ExpectError: true,
			Timeout:     20 * time.Second,
		})
		if result.ExitCode != 1 {
			t.Errorf("exit code = %d, want 1", result.ExitCode)
		}
		if !strings.Contains(result.Stderr+result.Stdout, "A prompt is required when using the -p/--print flag") {
			t.Errorf("output missing prompt-required error: %q%q", result.Stderr, result.Stdout)
		}
	})

	t.Run("should prioritize command line prompt over stdin when both are provided", func(t *testing.T) {
		skipWithoutOpenAIKey(t)
		ctx := createTestContext(t)
		createTestConfig(t, ctx, missingPromptConfig())
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"-p", "--config", ctx.ConfigPath, "Command line prompt"},
			Env:         env,
			Input:       "Stdin input that should be ignored",
			ExpectError: true,
			Timeout:     20 * time.Second,
		})
		if result.ExitCode == 0 {
			t.Errorf("exit code = 0, want non-zero")
		}
		if strings.Contains(result.Stderr+result.Stdout, "A prompt is required when using the -p/--print flag") {
			t.Errorf("output unexpectedly shows prompt-required error")
		}
	})

	t.Run("should not require prompt when using --agent flag with -p", func(t *testing.T) {
		ctx := createTestContext(t)
		createTestConfig(t, ctx, missingPromptConfig())
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"-p", "--config", ctx.ConfigPath, "--agent", "test/agent"},
			Env:         env,
			ExpectError: true,
			Timeout:     20 * time.Second,
		})
		if strings.Contains(result.Stderr+result.Stdout, "A prompt is required when using the -p/--print flag") {
			t.Errorf("output unexpectedly shows prompt-required error")
		}
	})
}
