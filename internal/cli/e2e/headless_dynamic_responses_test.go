// headless 动态响应端到端测试：按问题内容应答、非流式应答、多模型多服务器与自定义请求处理。
// 来源：extensions/cli/e2e/headless-dynamic-responses.test.ts
package e2e

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHeadlessDynamicResponses(t *testing.T) {
	t.Run("should respond dynamically based on prompt content", func(t *testing.T) {
		ctx := createTestContext(t)
		mockServer := setupMockLLMTest(t, ctx, MockLLMServerOptions{
			Response: LLMResponseFunc(func(prompt string) string {
				switch {
				case strings.Contains(prompt, "weather"):
					return "It's sunny and 72°F today!"
				case strings.Contains(prompt, "What time is it"):
					return "The current time is 3:30 PM."
				default:
					return "I don't understand your question."
				}
			}),
		})

		weatherResult := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", ctx.ConfigPath, "What's the weather like?"},
			Timeout: 15 * time.Second,
		})
		if !strings.Contains(weatherResult.Stdout, "It's sunny and 72°F today!") {
			t.Errorf("weather stdout = %q", weatherResult.Stdout)
		}
		timeResult := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", ctx.ConfigPath, "What time is it?"},
			Timeout: 15 * time.Second,
		})
		if !strings.Contains(timeResult.Stdout, "The current time is 3:30 PM.") {
			t.Errorf("time stdout = %q", timeResult.Stdout)
		}
		unknownResult := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", ctx.ConfigPath, "Tell me about quantum physics"},
			Timeout: 15 * time.Second,
		})
		if !strings.Contains(unknownResult.Stdout, "I don't understand your question.") {
			t.Errorf("unknown stdout = %q", unknownResult.Stdout)
		}
		// 每次运行一次提示词请求 + 一次标题请求。
		if len(mockServer.Requests) != 6 {
			t.Errorf("requests = %d, want 6", len(mockServer.Requests))
		}
	})

	t.Run("should work with non-streaming responses", func(t *testing.T) {
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{
			Response:  "Non-streaming response",
			Streaming: boolPtr(false),
		})
		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", ctx.ConfigPath, "Test non-streaming"},
			Timeout: 15 * time.Second,
		})
		if !strings.Contains(result.Stdout, "Non-streaming response") {
			t.Errorf("stdout = %q", result.Stdout)
		}
		if result.ExitCode != 0 {
			t.Errorf("exit code = %d, want 0", result.ExitCode)
		}
	})

	t.Run("should handle multiple mock servers for different models", func(t *testing.T) {
		ctx := createTestContext(t)
		gpt4Server := createMockLLMServer(t, MockLLMServerOptions{Response: "Response from GPT-4"})
		claudeServer := createMockLLMServer(t, MockLLMServerOptions{Response: "Response from Claude"})

		configContent := fmt.Sprintf(`name: Multi-Model Assistant
version: 1.0.0
schema: v1
models:
  - name: test-gpt-4
    model: gpt-4
    provider: openai
    contextLength: 128000
%s
    apiBase: %s
    roles:
      - chat
  - name: test-claude
    model: claude-2
    provider: anthropic
    contextLength: 128000
%s
    apiBase: %s
`, fixtureApiKeyLine("    ", fixtureKey("one")), gpt4Server.URL, fixtureApiKeyLine("    ", fixtureKey("two")), claudeServer.URL)
		configPath := filepath.Join(ctx.TestDir, "multi-model-config.yaml")
		writeFileT(t, configPath, configContent)
		ctx.ConfigPath = configPath
		writeOnboardingFlag(t, ctx.TestDir)

		result := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", ctx.ConfigPath, "Hello"},
			Timeout: 15 * time.Second,
		})
		if !strings.Contains(result.Stdout, "Response from GPT-4") {
			t.Errorf("stdout = %q", result.Stdout)
		}
		// 提示词请求与标题请求都走被选中的模型。
		if len(gpt4Server.Requests) != 2 {
			t.Errorf("gpt4 requests = %d, want 2", len(gpt4Server.Requests))
		}
		if len(claudeServer.Requests) != 0 {
			t.Errorf("claude requests = %d, want 0", len(claudeServer.Requests))
		}
	})

	t.Run("should allow custom request handling", func(t *testing.T) {
		ctx := createTestContext(t)
		responses := []string{"First response", "Second response", "Third response"}
		requestCount := 0
		mockServer := createMockLLMServer(t, MockLLMServerOptions{
			CustomHandler: func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				body := readJSONBody(r)
				// 会话标题是非流式的小调用；回答它但不消耗脚本序列。
				response := "Session Title"
				if body["stream"] != false {
					response = responses[requestCount%len(responses)]
					requestCount++
				}
				streamHead(w)
				writeSSEChunk(w, map[string]any{"choices": []any{map[string]any{
					"delta": map[string]any{"content": response}, "index": 0,
				}}})
				_, _ = w.Write([]byte("data: [DONE]\n\n"))
			},
		})

		configPath := filepath.Join(ctx.TestDir, "test-config.yaml")
		writeFileT(t, configPath, createMockLLMConfig(mockServer, ""))
		ctx.ConfigPath = configPath
		writeOnboardingFlag(t, ctx.TestDir)

		for i := 0; i < 3; i++ {
			result := runCLI(t, ctx, CLIRunOptions{
				Args:    []string{"-p", "--config", ctx.ConfigPath, fmt.Sprintf("Request %d", i+1)},
				Timeout: 15 * time.Second,
			})
			if !strings.Contains(result.Stdout, responses[i]) {
				t.Errorf("run %d stdout = %q, want %q", i+1, result.Stdout, responses[i])
			}
		}
	})
}

func boolPtr(value bool) *bool {
	return &value
}
