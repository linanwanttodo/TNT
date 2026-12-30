// 管道输入到 TUI 模式 / headless 参数处理端到端测试。
// 来源：extensions/cli/e2e/pipe-input-tui.test.ts
package e2e

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

func pipeInputConfig() string {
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

var semverPattern = regexp.MustCompile(`\d+\.\d+\.\d+`)

func TestPipeInputTUI(t *testing.T) {
	testEnv := map[string]string{"OPENAI_API_KEY": fixtureKey("env")}

	t.Run("piped input handling in test environment", func(t *testing.T) {
		t.Run("should maintain backward compatibility with explicit -p flag", func(t *testing.T) {
			ctx := createTestContext(t)
			createTestConfig(t, ctx, pipeInputConfig())
			result := runCLI(t, ctx, CLIRunOptions{
				Args:    []string{"-p", "--config", ctx.ConfigPath},
				Env:     testEnv,
				Input:   "Explicit headless mode",
				Timeout: 20 * time.Second,
			})
			if !strings.Contains(result.Stderr, "A prompt is required when using the -p/--print flag") {
				t.Errorf("stderr = %q, want prompt-required error", result.Stderr)
			}
			if result.ExitCode == 0 {
				t.Errorf("exit code = 0, want non-zero")
			}
		})

		t.Run("should handle explicit -p flag with prompt argument", func(t *testing.T) {
			skipWithoutOpenAIKey(t)
			ctx := createTestContext(t)
			createTestConfig(t, ctx, pipeInputConfig())
			result := runCLI(t, ctx, CLIRunOptions{
				Args:    []string{"-p", "--config", ctx.ConfigPath, "Test prompt"},
				Env:     testEnv,
				Timeout: 20 * time.Second,
			})
			if result.ExitCode == 0 {
				t.Errorf("exit code = 0, want non-zero")
			}
			if strings.Contains(result.Stderr, "A prompt is required when using the -p/--print flag") {
				t.Errorf("stderr = %q, must not mention prompt-required error", result.Stderr)
			}
		})

		t.Run("should try to start TUI mode when no explicit flags are provided", func(t *testing.T) {
			ctx := createTestContext(t)
			createTestConfig(t, ctx, pipeInputConfig())
			result := runCLI(t, ctx, CLIRunOptions{
				Args:    []string{"--config", ctx.ConfigPath},
				Env:     testEnv,
				Input:   "This will be ignored in test environment",
				Timeout: 20 * time.Second,
			})
			if strings.Contains(result.Stderr, "A prompt is required when using the -p/--print flag") {
				t.Errorf("stderr = %q, must not mention prompt-required error", result.Stderr)
			}
			if result.ExitCode == 0 {
				t.Errorf("exit code = 0, want non-zero")
			}
		})

		t.Run("should handle platform differences in subprocess execution", func(t *testing.T) {
			ctx := createTestContext(t)
			createTestConfig(t, ctx, pipeInputConfig())
			result := runCLI(t, ctx, CLIRunOptions{
				Args:    []string{"--config", ctx.ConfigPath, "Test cross-platform"},
				Env:     testEnv,
				Timeout: 20 * time.Second,
			})
			if strings.Contains(result.Stderr, "A prompt is required when using the -p/--print flag") {
				t.Errorf("stderr = %q, must not mention prompt-required error", result.Stderr)
			}
		})
	})

	t.Run("configuration and environment handling", func(t *testing.T) {
		t.Run("should handle invalid configuration gracefully", func(t *testing.T) {
			ctx := createTestContext(t)
			createTestConfig(t, ctx, "invalid: yaml\nno: models: here")
			result := runCLI(t, ctx, CLIRunOptions{
				Args:    []string{"--config", ctx.ConfigPath},
				Env:     testEnv,
				Timeout: 20 * time.Second,
			})
			if result.ExitCode == 0 {
				t.Errorf("exit code = 0, want non-zero")
			}
		})

		t.Run("should handle missing config file", func(t *testing.T) {
			ctx := createTestContext(t)
			result := runCLI(t, ctx, CLIRunOptions{
				Args:    []string{"--config", "/nonexistent/config.yaml"},
				Env:     testEnv,
				Timeout: 20 * time.Second,
			})
			if result.ExitCode == 0 {
				t.Errorf("exit code = 0, want non-zero")
			}
		})

		t.Run("should handle various environment variables", func(t *testing.T) {
			ctx := createTestContext(t)
			createTestConfig(t, ctx, pipeInputConfig())
			envs := []map[string]string{
				{"OPENAI_API_KEY": fixtureKey("env"), "NODE_ENV": "production"},
				{"OPENAI_API_KEY": fixtureKey("env"), "NODE_ENV": "development"},
				{"OPENAI_API_KEY": fixtureKey("env"), "CI": "true"},
			}
			for _, env := range envs {
				_ = runCLI(t, ctx, CLIRunOptions{
					Args:    []string{"--config", ctx.ConfigPath},
					Env:     env,
					Timeout: 20 * time.Second,
				})
			}
		})
	})

	t.Run("argument processing", func(t *testing.T) {
		t.Run("should handle various flag combinations", func(t *testing.T) {
			skipWithoutOpenAIKey(t)
			ctx := createTestContext(t)
			createTestConfig(t, ctx, pipeInputConfig())
			combinations := [][]string{
				{"--verbose", "--config", ctx.ConfigPath},
				{"--config", ctx.ConfigPath, "--verbose"},
				{"--config", ctx.ConfigPath, "prompt with spaces"},
			}
			for _, args := range combinations {
				_ = runCLI(t, ctx, CLIRunOptions{
					Args:    args,
					Env:     testEnv,
					Timeout: 20 * time.Second,
				})
			}
		})

		t.Run("should handle help and version flags", func(t *testing.T) {
			ctx := createTestContext(t)
			helpResult := runCLI(t, ctx, CLIRunOptions{
				Args:    []string{"--help"},
				Timeout: 20 * time.Second,
			})
			if helpResult.ExitCode != 0 {
				t.Errorf("--help exit code = %d, want 0", helpResult.ExitCode)
			}
			if !strings.Contains(helpResult.Stdout, "TNT") {
				t.Errorf("--help stdout missing \"TNT\": %q", helpResult.Stdout)
			}
			versionResult := runCLI(t, ctx, CLIRunOptions{
				Args:    []string{"--version"},
				Timeout: 20 * time.Second,
			})
			if versionResult.ExitCode != 0 {
				t.Errorf("--version exit code = %d, want 0", versionResult.ExitCode)
			}
			if !semverPattern.MatchString(versionResult.Stdout) {
				t.Errorf("--version stdout = %q, want semver", versionResult.Stdout)
			}
		})
	})
}

// 说明（对齐 TS 文件末尾注释）：pipe input 检测本身依赖真实 TTY，子进程测试只覆盖
// 显式 flag 的向后兼容、参数处理与错误路径。
