// headless 运行中的 @-mention 上下文展开测试。
// 来源：extensions/cli/e2e/headless-at-mentions.test.ts
package e2e

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHeadlessAtMentions(t *testing.T) {
	t.Run("sends the mentioned file's contents alongside the prompt", func(t *testing.T) {
		ctx := createTestContext(t)
		mockServer := setupMockLLMTest(t, ctx, MockLLMServerOptions{
			Response: "The parser throws on the marker line.",
		})
		writeFileT(t, filepath.Join(ctx.TestDir, "subject.ts"), "export const marker = onlyInThisFile;\n")

		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", ctx.ConfigPath, "why fails @subject.ts ?"},
			Timeout: 15 * time.Second,
		})
		if result.ExitCode != 0 {
			t.Fatalf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}

		if len(mockServer.Requests) == 0 {
			t.Fatal("no requests recorded")
		}
		userMessage := findUserMessage(mockServer.requestBody(0))
		if userMessage == nil {
			t.Fatal("no user message in first request")
		}
		content := messageContent(userMessage)
		// 展开内容作为上下文块前置，用户输入保持原样。
		if !strings.Contains(content, `<context name="subject.ts">`) {
			t.Errorf("user message missing context block: %q", content)
		}
		if !strings.Contains(content, "onlyInThisFile") {
			t.Errorf("user message missing file content: %q", content)
		}
		if !strings.Contains(content, "why fails @subject.ts ?") {
			t.Errorf("user message missing typed prompt: %q", content)
		}
	})

	t.Run("leaves a prompt without mentions untouched", func(t *testing.T) {
		ctx := createTestContext(t)
		mockServer := setupMockLLMTest(t, ctx, MockLLMServerOptions{
			Response: "The parser throws on the marker line.",
		})
		writeFileT(t, filepath.Join(ctx.TestDir, "subject.ts"), "export const marker = onlyInThisFile;\n")

		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", ctx.ConfigPath, "Say hello"},
			Timeout: 15 * time.Second,
		})
		if result.ExitCode != 0 {
			t.Fatalf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}
		if len(mockServer.Requests) == 0 {
			t.Fatal("no requests recorded")
		}
		userMessage := findUserMessage(mockServer.requestBody(0), "Say hello")
		if userMessage == nil {
			t.Fatal("no user message containing \"Say hello\"")
		}
		content := messageContent(userMessage)
		if !strings.Contains(content, "Say hello") {
			t.Errorf("user message missing prompt: %q", content)
		}
		if strings.Contains(content, `name="subject.ts"`) {
			t.Errorf("user message unexpectedly mentions subject.ts: %q", content)
		}
		if strings.Contains(content, "onlyInThisFile") {
			t.Errorf("user message unexpectedly carries file content: %q", content)
		}
	})
}
