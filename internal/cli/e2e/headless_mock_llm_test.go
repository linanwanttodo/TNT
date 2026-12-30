// 用 mock 服务器跑通 headless 模式的基础输出与请求形态。
// 来源：extensions/cli/e2e/headless-mock-llm.test.ts
package e2e

import (
	"strings"
	"testing"
	"time"
)

func TestHeadlessMockLLM(t *testing.T) {
	t.Run(`should output "Hello World!" when using tnt -p "Hi"`, func(t *testing.T) {
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{Response: "Hello World!"})

		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", ctx.ConfigPath, "Hi"},
			Timeout: 15 * time.Second,
		})
		if !strings.Contains(result.Stdout, "Hello World!") {
			t.Errorf("stdout = %q, want it to contain \"Hello World!\"", result.Stdout)
		}
		if result.ExitCode != 0 {
			t.Errorf("exit code = %d, want 0", result.ExitCode)
		}
	})

	t.Run("should handle streaming responses correctly", func(t *testing.T) {
		ctx := createTestContext(t)
		mockServer := setupMockLLMTest(t, ctx, MockLLMServerOptions{Response: "Hello World!"})

		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", ctx.ConfigPath, "Say hello"},
			Timeout: 15 * time.Second,
		})
		if !strings.Contains(result.Stdout, "Hello World!") {
			t.Errorf("stdout = %q, want it to contain \"Hello World!\"", result.Stdout)
		}
		if result.ExitCode != 0 {
			t.Errorf("exit code = %d, want 0", result.ExitCode)
		}
		// 提示词请求 + 标题请求并发发出，用请求形态而非到达顺序来区分。
		if len(mockServer.Requests) != 2 {
			t.Fatalf("requests = %d, want 2", len(mockServer.Requests))
		}
		titleSeen := false
		mainSeen := false
		for i := range mockServer.Requests {
			body := mockServer.requestBody(i)
			if body["stream"] == false {
				titleSeen = true
			}
			if findUserMessage(body, "Say hello") != nil {
				mainSeen = true
			}
		}
		if !titleSeen {
			t.Error("no non-streaming title request seen")
		}
		if !mainSeen {
			t.Error("no prompt request containing \"Say hello\" seen")
		}
	})

	t.Run("should work with longer prompts", func(t *testing.T) {
		ctx := createTestContext(t)
		mockServer := setupMockLLMTest(t, ctx, MockLLMServerOptions{Response: "Hello World!"})
		const prompt = "Please respond with exactly 'Hello World!' and nothing else"

		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", ctx.ConfigPath, prompt},
			Timeout: 15 * time.Second,
		})
		if !strings.Contains(result.Stdout, "Hello World!") {
			t.Errorf("stdout = %q", result.Stdout)
		}
		if result.ExitCode != 0 {
			t.Errorf("exit code = %d, want 0", result.ExitCode)
		}
		if len(mockServer.Requests) != 2 {
			t.Errorf("requests = %d, want 2", len(mockServer.Requests))
		}
		mainSeen := false
		for i := range mockServer.Requests {
			if findUserMessage(mockServer.requestBody(i), prompt) != nil {
				mainSeen = true
			}
		}
		if !mainSeen {
			t.Error("no request carrying the prompt seen")
		}
	})
}
