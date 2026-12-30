// headless `--org` 标志端到端测试：交互模式拒绝、headless 接受、子命令继承。
// 来源：extensions/cli/e2e/headless-org-flag.test.ts
package e2e

import (
	"strings"
	"testing"
)

func orgFlagConfig() string {
	return `name: Test Assistant
version: 1.0.0
schema: v1
models:
  - name: test-model
    model: gpt-4
    provider: openai
    apiBase: http://127.0.0.1:9/v1
` + fixtureApiKeyLine("    ", fixtureKey("default"))
}

func TestHeadlessOrgFlag(t *testing.T) {
	testEnv := map[string]string{
		"OPENAI_API_KEY": fixtureKey("env"),
		"TNT_API_KEY":    fixtureKey("env"),
	}

	t.Run("should fail when --org is used without -p flag (interactive mode)", func(t *testing.T) {
		ctx := createTestContext(t)
		createTestConfig(t, ctx, orgFlagConfig())
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"--config", ctx.ConfigPath, "--org", "my-org", "Test prompt"},
			Env:         testEnv,
			ExpectError: true,
		})
		if result.ExitCode == 0 {
			t.Errorf("exit code = 0, want non-zero")
		}
		if !strings.Contains(result.Stderr, "Cannot start TUI in TTY-less environment") {
			t.Errorf("stderr = %q, want TTY-less TUI error", result.Stderr)
		}
	})

	t.Run("should accept --org flag with -p flag (headless mode)", func(t *testing.T) {
		ctx := createTestContext(t)
		createTestConfig(t, ctx, orgFlagConfig())
		// 端口 9 是 discard，没有监听者，provider 调用会立刻被拒；这里测的是 flag 不是网络。
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"-p", "--config", ctx.ConfigPath, "--org", "my-org", "Test prompt"},
			Env:         testEnv,
			ExpectError: true,
		})
		if strings.Contains(result.Stderr, "--org flag is only supported in headless mode (with -p/--print flag)") {
			t.Errorf("stderr = %q, must not reject --org in headless mode", result.Stderr)
		}
	})

	t.Run("should inherit --org flag from parent command", func(t *testing.T) {
		ctx := createTestContext(t)
		createTestConfig(t, ctx, orgFlagConfig())
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"--org", "test-org", "chat", "-p", "--config", ctx.ConfigPath, "Test prompt"},
			Env:         testEnv,
			ExpectError: true,
		})
		if strings.Contains(result.Stderr, "--org flag is only supported in headless mode (with -p/--print flag)") {
			t.Errorf("stderr = %q, must not reject inherited --org", result.Stderr)
		}
	})
}
