// mock LLM 服务器：以 OpenAI 流式 SSE 协议应答，供 headless/ACP 等 e2e 测试复用。
// 来源：extensions/cli/test-utils/mock-llm-server.ts
package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// MockLLMRequest 是 mock 服务器记录到的一次请求。
type MockLLMRequest struct {
	Method    string
	URL       string
	Body      any
	Timestamp time.Time
}

// LLMResponseFunc 根据最后一条 user 消息内容动态生成回答。
type LLMResponseFunc func(prompt string) string

// MockLLMServerOptions 对应 TS 的 MockLLMServerOptions。
type MockLLMServerOptions struct {
	Response      any // string 或 LLMResponseFunc
	Streaming     *bool
	Usage         map[string]any
	CustomHandler func(w http.ResponseWriter, r *http.Request)
}

// MockLLMServer 暴露请求记录与 URL，便于测试断言。
type MockLLMServer struct {
	Server   *httptest.Server
	URL      string
	Requests []MockLLMRequest
	mu       sync.Mutex
}

func (s *MockLLMServer) record(req MockLLMRequest) {
	s.mu.Lock()
	s.Requests = append(s.Requests, req)
	s.mu.Unlock()
}

// RequestBodies 返回能按 JSON 解析的请求体列表（与 TS 里任意访问 body 的写法等价）。
func (s *MockLLMServer) requestBody(index int) map[string]any {
	if index < 0 || index >= len(s.Requests) {
		return nil
	}
	body, _ := s.Requests[index].Body.(map[string]any)
	return body
}

func writeSSEChunk(w http.ResponseWriter, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	fmt.Fprintf(w, "data: %s\n\n", raw)
}

// createMockLLMServer 启动 mock 服务器；测试结束自动关闭。
func createMockLLMServer(t *testing.T, opts MockLLMServerOptions) *MockLLMServer {
	t.Helper()
	streaming := true
	if opts.Streaming != nil {
		streaming = *opts.Streaming
	}
	mock := &MockLLMServer{}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if opts.CustomHandler != nil {
			opts.CustomHandler(w, r)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var parsed any
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &parsed); err != nil {
				parsed = string(raw)
			}
		}
		mock.record(MockLLMRequest{
			Method:    r.Method,
			URL:       r.URL.RequestURI(),
			Body:      parsed,
			Timestamp: time.Now(),
		})

		if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"Not found"}`))
			return
		}

		body, _ := parsed.(map[string]any)
		prompt := lastUserPrompt(body)
		responseText := "Hello World!"
		switch response := opts.Response.(type) {
		case string:
			responseText = response
		case LLMResponseFunc:
			responseText = response(prompt)
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.WriteHeader(http.StatusOK)

		if streaming {
			words := strings.Split(responseText, " ")
			for index, word := range words {
				content := word
				if index > 0 {
					content = " " + word
				}
				writeSSEChunk(w, map[string]any{
					"choices": []any{map[string]any{
						"delta": map[string]any{"content": content},
						"index": 0,
					}},
				})
			}
		} else {
			writeSSEChunk(w, map[string]any{
				"choices": []any{map[string]any{
					"delta": map[string]any{"content": responseText},
					"index": 0,
				}},
			})
		}

		if opts.Usage != nil && body["stream"] != false {
			writeSSEChunk(w, map[string]any{"choices": []any{}, "usage": opts.Usage})
		}
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	})

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	mock.Server = server
	mock.URL = server.URL
	return mock
}

// lastUserPrompt 取最后一条非 harness 提醒的 user 消息内容。
func lastUserPrompt(body map[string]any) string {
	messages, _ := body["messages"].([]any)
	prompt := ""
	for _, entry := range messages {
		message, ok := entry.(map[string]any)
		if !ok || isHarnessReminderMessage(message) {
			continue
		}
		if message["role"] != "user" {
			continue
		}
		if text, ok := message["content"].(string); ok {
			prompt = text
		}
	}
	return prompt
}

// createMockLLMConfig 生成指向 mock 服务器的助手配置。
func createMockLLMConfig(server *MockLLMServer, modelName string) string {
	if modelName == "" {
		modelName = "gpt-4"
	}
	return fmt.Sprintf(`name: Test Assistant
version: 1.0.0
schema: v1
models:
  - name: test-%s
    model: %s
    provider: openai
    contextLength: 200000
    apiKey: test-key
    apiBase: %s
    roles:
      - chat
`, modelName, modelName, server.URL)
}

// setupMockLLMTest 拉起 mock 服务器、写配置文件并放上跳过 onboarding 的标记。
func setupMockLLMTest(t *testing.T, ctx *CLITestContext, opts MockLLMServerOptions) *MockLLMServer {
	t.Helper()
	server := createMockLLMServer(t, opts)
	configPath := filepath.Join(ctx.TestDir, "test-config.yaml")
	if err := os.WriteFile(configPath, []byte(createMockLLMConfig(server, "")), 0o644); err != nil {
		t.Fatalf("write mock config: %v", err)
	}
	ctx.ConfigPath = configPath
	writeOnboardingFlag(t, ctx.TestDir)
	return server
}

// writeOnboardingFlag 写入 .tnt/.onboarding_complete 以跳过 onboarding。
func writeOnboardingFlag(t *testing.T, testDir string) {
	t.Helper()
	flagPath := filepath.Join(testDir, ".tnt", ".onboarding_complete")
	if err := os.MkdirAll(filepath.Dir(flagPath), 0o755); err != nil {
		t.Fatalf("mkdir onboarding: %v", err)
	}
	if err := os.WriteFile(flagPath, []byte(time.Now().UTC().Format(time.RFC3339)), 0o644); err != nil {
		t.Fatalf("write onboarding flag: %v", err)
	}
}
