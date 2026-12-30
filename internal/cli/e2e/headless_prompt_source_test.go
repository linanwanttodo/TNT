// headless 提示词来源守卫：-p 缺提示词、--prompt 文本、--prompt 指向本地文件。
// 来源：extensions/cli/e2e/headless-prompt-source.test.ts
package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

const promptUsageBlock = `tnt -p "please review my current git diff"`

func promptSourceConfig() string {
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

func TestHeadlessPromptSource(t *testing.T) {
	env := map[string]string{"OPENAI_API_KEY": fixtureKey("env")}

	t.Run("refuses -p with no prompt source at all", func(t *testing.T) {
		ctx := createTestContext(t)
		createTestConfig(t, ctx, promptSourceConfig())
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"--config", ctx.ConfigPath, "-p"},
			Env:         env,
			ExpectError: true,
		})
		if result.ExitCode == 0 {
			t.Errorf("exit code = 0, want non-zero")
		}
		if !strings.Contains(result.Stderr, promptUsageBlock) {
			t.Errorf("stderr = %q, want usage block", result.Stderr)
		}
	})

	t.Run("accepts -p when --prompt is the only prompt source", func(t *testing.T) {
		ctx := createTestContext(t)
		createTestConfig(t, ctx, promptSourceConfig())
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"--config", ctx.ConfigPath, "-p", "--prompt", "hello there"},
			Env:         env,
			ExpectError: true,
		})
		// 守卫自己的文案里把 --prompt 列为满足方式；用了它就必须能过守卫。
		// 轮次仍会失败（端口 9 无监听），但失败在请求上而不是参数校验。
		if strings.Contains(result.Stderr, promptUsageBlock) {
			t.Errorf("stderr = %q, must not reject --prompt as a prompt source", result.Stderr)
		}
	})

	t.Run("accepts -p when --prompt names a local file", func(t *testing.T) {
		ctx := createTestContext(t)
		createTestConfig(t, ctx, promptSourceConfig())
		promptFile := filepath.Join(ctx.TestDir, "extra.md")
		writeFileT(t, promptFile, "Review the diff.\n")
		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"--config", ctx.ConfigPath, "-p", "--prompt", promptFile},
			Env:         env,
			ExpectError: true,
		})
		if strings.Contains(result.Stderr, promptUsageBlock) {
			t.Errorf("stderr = %q, must not reject --prompt file as a prompt source", result.Stderr)
		}
	})
}
