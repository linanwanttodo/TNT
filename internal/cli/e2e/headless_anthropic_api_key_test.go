// ANTHROPIC_API_KEY 环境变量下的 headless 运行，以及 Claude 模型配 OpenAI provider 的拒绝。
// 来源：extensions/cli/e2e/headless-anthropic-api-key.test.ts
package e2e

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHeadlessAnthropicAPIKey(t *testing.T) {
	t.Run("should work when ANTHROPIC_API_KEY is set in environment", func(t *testing.T) {
		ctx := createTestContext(t)
		mockServer := createMockLLMServer(t, MockLLMServerOptions{
			Response: "Hello! This is a response from Claude.",
		})

		// 模型与 provider 必须匹配：CLI 会拒绝 OpenAI provider 下的 Claude 模型，而 mock 说的是 OpenAI 协议。
		configContent := fmt.Sprintf(`name: Test Assistant
version: 1.0.0
schema: v1
models:
  - name: test-model
    model: gpt-4o
    provider: openai
%s
    apiBase: %s
    roles:
      - chat
`, fixtureApiKeyLine("    ", fixtureKey("default")), mockServer.URL)
		configPath := filepath.Join(ctx.TestDir, "test-config.yaml")
		writeFileT(t, configPath, configContent)
		ctx.ConfigPath = configPath
		writeOnboardingFlag(t, ctx.TestDir)

		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", ctx.ConfigPath, "Hi there"},
			Env:     map[string]string{"ANTHROPIC_API_KEY": fixtureKey("env")},
			Timeout: 15 * time.Second,
		})

		if !strings.Contains(result.Stdout, "Hello! This is a response from Claude.") {
			t.Errorf("stdout = %q, want answer", result.Stdout)
		}
		if result.ExitCode != 0 {
			t.Errorf("exit code = %d, want 0", result.ExitCode)
		}
		// 提示词请求 + 新会话的标题请求。
		if len(mockServer.Requests) != 2 {
			t.Errorf("requests = %d, want 2", len(mockServer.Requests))
		}

		// 找到携带用户输入的那条 user 消息；环境上下文如今附在第一条 user 消息上。
		if len(mockServer.Requests) == 0 {
			t.Fatal("no requests recorded")
		}
		userMessage := findUserMessage(mockServer.requestBody(0), "Hi there")
		if userMessage == nil {
			t.Fatal("no user message containing \"Hi there\"")
		}
		if !strings.Contains(messageContent(userMessage), "Hi there") {
			t.Errorf("user message content = %q, want it to contain \"Hi there\"", messageContent(userMessage))
		}
	})

	t.Run("refuses a Claude model configured under an OpenAI provider", func(t *testing.T) {
		ctx := createTestContext(t)
		configContent := fmt.Sprintf(`name: Test Assistant
version: 1.0.0
schema: v1
models:
  - name: mismatch
    model: claude-sonnet-4-5
    provider: openai
%s
    apiBase: http://127.0.0.1:1
    roles:
      - chat
`, fixtureApiKeyLine("    ", fixtureKey("default")))
		configPath := filepath.Join(ctx.TestDir, "mismatch-config.yaml")
		writeFileT(t, configPath, configContent)
		writeOnboardingFlag(t, ctx.TestDir)

		result := runCLI(t, ctx, CLIRunOptions{
			Args:        []string{"-p", "--config", configPath, "Hi there"},
			Env:         map[string]string{"ANTHROPIC_API_KEY": fixtureKey("env")},
			Timeout:     15 * time.Second,
			ExpectError: true,
		})

		output := result.Stdout + "\n" + result.Stderr
		if !strings.Contains(output, "is a Claude model, but it is configured with provider: openai") {
			t.Errorf("output = %q, want provider mismatch error", output)
		}
		if result.ExitCode == 0 {
			t.Errorf("exit code = 0, want non-zero")
		}
	})
}
