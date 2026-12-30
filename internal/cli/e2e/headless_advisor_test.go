// Advisor 工具端到端测试：主模型调用 Advisor，CLI 找 advisor role 的模型复审，复审结果回到主模型。
// 来源：extensions/cli/e2e/headless-advisor.test.ts
package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const reviewerPromptMarker = "You are the reviewer for a coding agent"

func TestHeadlessAdvisor(t *testing.T) {
	var (
		mu               sync.Mutex
		mainRequests     []map[string]any
		reviewerRequests []map[string]any
	)
	ctx := createTestContext(t)

	mockServer := createMockLLMServer(t, MockLLMServerOptions{
		CustomHandler: func(w http.ResponseWriter, r *http.Request) {
			body := readJSONBody(r)
			if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte("Not found"))
				return
			}

			isReviewer := false
			if messages := requestMessages(body); len(messages) > 0 {
				if system, ok := messages[0]["content"].(string); ok && strings.Contains(system, reviewerPromptMarker) {
					isReviewer = true
				}
			}
			if isReviewer {
				mu.Lock()
				reviewerRequests = append(reviewerRequests, body)
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id":      "review-1",
					"object":  "chat.completion",
					"created": 0,
					"model":   body["model"],
					"choices": []any{map[string]any{
						"index": 0,
						"message": map[string]any{
							"role":    "assistant",
							"content": `{"notes":[{"severity":"concern","note":"The Windows path was never run."}]}`,
						},
						"finish_reason": "stop",
					}},
					"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
				})
				return
			}

			if body["stream"] != true {
				// 与本次轮次并行的会话标题调用。
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id":      "title-1",
					"object":  "chat.completion",
					"created": 0,
					"model":   body["model"],
					"choices": []any{map[string]any{
						"index":         0,
						"message":       map[string]any{"role": "assistant", "content": "Advisor review"},
						"finish_reason": "stop",
					}},
				})
				return
			}

			mu.Lock()
			mainRequests = append(mainRequests, body)
			count := len(mainRequests)
			mu.Unlock()

			if count == 1 {
				writeSSEChunks(w, []any{
					map[string]any{"choices": []any{map[string]any{
						"index": 0,
						"delta": map[string]any{
							"role": "assistant",
							"tool_calls": []any{map[string]any{
								"index": 0, "id": "call_advisor", "type": "function",
								"function": map[string]any{"name": "Advisor", "arguments": ""},
							}},
						},
					}}},
					map[string]any{"choices": []any{map[string]any{
						"index": 0,
						"delta": map[string]any{"tool_calls": []any{map[string]any{
							"index": 0, "function": map[string]any{"arguments": "{}"},
						}}},
					}}},
					map[string]any{"choices": []any{map[string]any{
						"index": 0, "delta": map[string]any{}, "finish_reason": "tool_calls",
					}}},
				})
				return
			}

			writeSSEChunks(w, []any{
				map[string]any{"choices": []any{map[string]any{
					"index": 0,
					"delta": map[string]any{"role": "assistant", "content": "Finished after the review."},
				}}},
				map[string]any{
					"choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}},
					"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 2, "total_tokens": 12},
				},
			})
		},
	})

	configPath := filepath.Join(ctx.TestDir, "advisor-config.yaml")
	configContent := fmt.Sprintf(`name: Advisor
version: 0.0.1
schema: v1
models:
  - name: main
    provider: openai
    model: gpt-4
    contextLength: 128000
    apiKey: test-key
    apiBase: %s
    roles:
      - chat
  - name: reviewer
    provider: openai
    model: reviewer-model
    contextLength: 128000
    apiKey: test-key
    apiBase: %s
    roles:
      - advisor
`, mockServer.URL, mockServer.URL)
	writeFileT(t, configPath, configContent)
	ctx.ConfigPath = configPath
	writeOnboardingFlag(t, ctx.TestDir)

	result := runCLI(t, ctx, CLIRunOptions{
		Args:    []string{"-p", "--config", configPath, "Review your work before answering"},
		Timeout: time.Minute,
	})
	if result.ExitCode != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%s", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stdout, "Finished after the review.") {
		t.Errorf("stdout missing final answer: %q", result.Stdout)
	}

	mu.Lock()
	reviewers := append([]map[string]any(nil), reviewerRequests...)
	mains := append([]map[string]any(nil), mainRequests...)
	mu.Unlock()

	if len(reviewers) != 1 {
		t.Fatalf("reviewer requests = %d, want 1", len(reviewers))
	}
	if reviewers[0]["model"] != "reviewer-model" {
		t.Errorf("reviewer model = %v, want reviewer-model", reviewers[0]["model"])
	}
	reviewerMessages := requestMessages(reviewers[0])
	if len(reviewerMessages) < 2 {
		t.Fatalf("reviewer request messages = %d, want >= 2", len(reviewerMessages))
	}
	reviewerPrompt := messageContent(reviewerMessages[1])
	if !strings.Contains(reviewerPrompt, "The task the agent is working on:\nReview your work before answering") {
		t.Errorf("reviewer prompt missing task: %q", reviewerPrompt)
	}
	if !strings.Contains(reviewerPrompt, "calls Advisor({})") {
		t.Errorf("reviewer prompt missing Advisor call: %q", reviewerPrompt)
	}

	if len(mains) < 2 {
		t.Fatalf("main requests = %d, want >= 2", len(mains))
	}
	var toolContent string
	for _, message := range requestMessages(mains[1]) {
		if message["role"] == "tool" {
			toolContent = messageContent(message)
			break
		}
	}
	if !strings.Contains(toolContent, `<advisory severity="concern"`) {
		t.Errorf("tool message missing advisory tag: %q", toolContent)
	}
	if !strings.Contains(toolContent, "The Windows path was never run.") {
		t.Errorf("tool message missing note: %q", toolContent)
	}
	if strings.Contains(result.Stdout, "did not return a usable review") {
		t.Errorf("stdout mentions unusable review: %q", result.Stdout)
	}
}
