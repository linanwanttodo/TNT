// 测试用 mock LLM 服务器：按 OpenAI 流式协议回放一段固定回复。
//
// 来源：extensions/cli/test-utils/mock-llm-server.ts
package test_utils

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// TokenUsage 是 usage 块里的 token 计数。
type TokenUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// MockLLMServerOptions 是 mock 服务器配置。
type MockLLMServerOptions struct {
	// Response 是 chat completions 的回复；可以是字符串或按提示词计算的函数。
	Response func(prompt string) string
	// ResponseText 是 Response 为 nil 时使用的固定回复。
	ResponseText string
	// Streaming 为 true 时按词流式发送（默认 true）；响应格式始终是 SSE。
	Streaming *bool
	// Usage 在没有 choices 的 chunk 里报告的计数（仅流式请求）。
	Usage *TokenUsage
	// CustomHandler 接管请求。
	CustomHandler func(req *http.Request, res http.ResponseWriter)
}

// MockRequest 是服务器收到的一次请求。
type MockRequest struct {
	Method    string
	URL       string
	Body      any
	Timestamp time.Time
}

// MockLLMServer 是运行中的 mock LLM 服务器。
type MockLLMServer struct {
	Server   *http.Server
	Port     int
	URL      string
	Requests []MockRequest
	mu       sync.Mutex
}

// CreateMockLLMServer 创建一个监听 127.0.0.1 随机端口的 mock LLM 服务器。
func CreateMockLLMServer(options MockLLMServerOptions) (*MockLLMServer, error) {
	response := options.Response
	if response == nil {
		text := options.ResponseText
		if text == "" {
			text = "Hello World!"
		}
		response = func(string) string { return text }
	}
	streaming := true
	if options.Streaming != nil {
		streaming = *options.Streaming
	}
	usage := options.Usage

	mock := &MockLLMServer{}

	handler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if options.CustomHandler != nil {
			options.CustomHandler(req, w)
			return
		}
		// 防止浏览器相关问题的 CORS 头。
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if req.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}

		bodyBytes := make([]byte, 0, 1024)
		buffer := make([]byte, 4096)
		for {
			n, err := req.Body.Read(buffer)
			if n > 0 {
				bodyBytes = append(bodyBytes, buffer[:n]...)
			}
			if err != nil {
				break
			}
		}
		bodyText := string(bodyBytes)
		var parsed any
		if bodyText != "" {
			if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
				parsed = bodyText
			}
		}
		recorded := MockRequest{Method: req.Method, URL: req.URL.RequestURI(), Body: parsed, Timestamp: time.Now()}
		mock.mu.Lock()
		mock.Requests = append(mock.Requests, recorded)
		mock.mu.Unlock()

		if req.Method == http.MethodPost && req.URL.Path == "/chat/completions" {
			prompt := ""
			if body, ok := parsed.(map[string]any); ok {
				if messages, ok := body["messages"].([]any); ok {
					lastUser := ""
					for _, raw := range messages {
						message, ok := raw.(map[string]any)
						if !ok {
							continue
						}
						role, _ := message["role"].(string)
						if role == "user" && !IsHarnessReminderMessage(message) {
							if content, ok := message["content"].(string); ok {
								lastUser = content
							}
						}
					}
					prompt = lastUser
				}
			}

			responseText := response(prompt)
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
					escaped := strings.TrimSuffix(strings.TrimPrefix(mustJSONString(content), `"`), `"`)
					fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"%s\"},\"index\":0}]}\n\n", escaped)
				}
			} else {
				escaped := strings.TrimSuffix(strings.TrimPrefix(mustJSONString(responseText), `"`), `"`)
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"%s\"},\"index\":0}]}\n\n", escaped)
			}

			streamFlag := true
			if body, ok := parsed.(map[string]any); ok {
				if value, ok := body["stream"].(bool); ok {
					streamFlag = value
				}
			}
			if usage != nil && streamFlag {
				payload, _ := json.Marshal(map[string]any{"choices": []any{}, "usage": usage})
				fmt.Fprintf(w, "data: %s\n\n", payload)
			}
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"error":"Not found"}`)
	})

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := listener.Addr().(*net.TCPAddr).Port
	mock.Port = port
	mock.URL = fmt.Sprintf("http://127.0.0.1:%d", port)
	mock.Server = &http.Server{Handler: handler}
	go func() {
		_ = mock.Server.Serve(listener)
	}()
	return mock, nil
}

func mustJSONString(text string) string {
	encoded, _ := json.Marshal(text)
	return string(encoded)
}

// CreateMockLLMConfig 生成指向 mock 服务器的测试配置内容。
func CreateMockLLMConfig(mockServer *MockLLMServer, modelName string) string {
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
`, modelName, modelName, mockServer.URL)
}

// SetupMockLLMTest 搭好带 mock LLM 服务器的完整测试环境。
func SetupMockLLMTest(context *CLITestContext, options MockLLMServerOptions) (*MockLLMServer, error) {
	mockServer, err := CreateMockLLMServer(options)
	if err != nil {
		return nil, err
	}
	configPath := filepath.Join(context.TestDir, "test-config.yaml")
	if err := os.WriteFile(configPath, []byte(CreateMockLLMConfig(mockServer, "")), 0o644); err != nil {
		return nil, err
	}
	context.ConfigPath = configPath

	onboardingFlagPath := filepath.Join(context.TestDir, ".tnt", ".onboarding_complete")
	if err := os.MkdirAll(filepath.Dir(onboardingFlagPath), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(onboardingFlagPath, []byte(time.Now().UTC().Format(time.RFC3339Nano)), 0o644); err != nil {
		return nil, err
	}
	return mockServer, nil
}

// CleanupMockLLMServer 关闭 mock 服务器，带兜底超时避免清理挂死。
func CleanupMockLLMServer(mockServer *MockLLMServer) {
	if mockServer == nil || mockServer.Server == nil {
		return
	}
	mockServer.Server.SetKeepAlivesEnabled(false)
	done := make(chan struct{})
	go func() {
		_ = mockServer.Server.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
	}
}
