// headless 最小配置端到端测试：只给配置文件路径、无 TTY 环境、缺少提示词。
// 来源：extensions/cli/e2e/headless-minimal.test.ts
package e2e

import (
	"path/filepath"
	"regexp"
	"testing"
)

func writeMinimalConfigFile(t *testing.T, ctx *CLITestContext) string {
	t.Helper()
	configPath := filepath.Join(ctx.TestDir, "test-config.yaml")
	writeFileT(t, configPath, "name: Test Assistant\nmodel: gpt-4\nprovider: openai")
	return configPath
}

func TestHeadlessMinimal(t *testing.T) {
	t.Run("should accept a config file path", func(t *testing.T) {
		skipWithoutOpenAIKey(t)
		ctx := createTestContext(t)
		configPath := writeMinimalConfigFile(t, ctx)
		// 没有真实 LLM 时会连不上 OpenAI，这里只验证能走过配置加载。
		_ = runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", configPath, "Hello"},
			Env:     map[string]string{"OPENAI_API_KEY": fixtureKey("env")},
			Timeout: 20e9,
		})
	})

	t.Run("should run in TTY-less environment with supplied prompt", func(t *testing.T) {
		skipWithoutOpenAIKey(t)
		ctx := createTestContext(t)
		configPath := writeMinimalConfigFile(t, ctx)
		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", configPath, "Hello, world!"},
			Env:     map[string]string{"OPENAI_API_KEY": fixtureKey("env"), "FORCE_NO_TTY": "true"},
			Timeout: 20e9,
		})
		// 关键是不因 TTY 挂起或崩溃。
		if regexp.MustCompile(`Cannot start TUI`).MatchString(result.Stderr) {
			t.Errorf("stderr = %q, must not mention TUI startup failure", result.Stderr)
		}
		if regexp.MustCompile(`raw mode`).MatchString(result.Stderr) {
			t.Errorf("stderr = %q, must not mention raw mode", result.Stderr)
		}
	})

	t.Run("should fail gracefully without a prompt in headless mode", func(t *testing.T) {
		ctx := createTestContext(t)
		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p"},
			Env:     map[string]string{"FORCE_NO_TTY": "true"},
			Timeout: 20e9,
		})
		if result.ExitCode == 0 {
			t.Errorf("exit code = 0, want non-zero")
		}
		if !regexp.MustCompile(`prompt is required|Usage`).MatchString(result.Stderr) {
			t.Errorf("stderr = %q, want prompt-required or usage text", result.Stderr)
		}
	})
}
