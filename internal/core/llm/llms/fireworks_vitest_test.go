// 文件用途：Fireworks provider 的 OpenAI 子类通用测试（请求形态、头部、流式结果、嵌入）。
// 来源：core/llm/llms/Fireworks.vitest.ts + core/llm/llms/test-utils/openai-test-utils.ts
package llms

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

const testAPIKey = "test-key"

// openAISubclassTest 封装一次“捕获请求 + 断言”的共享流程。
type openAISubclassTest struct {
	name         string
	providerName string
	apiBase      string
	run          func(t *testing.T, llm *OpenAI, server *httptest.Server, captured *capturedRequest)
	stream       bool
	responseJSON any
}

type capturedRequest struct {
	method  string
	path    string
	headers http.Header
	body    map[string]any
}

// runOpenAISubclassTests 用 httptest 服务器跑一组 OpenAI 子类请求断言。
func runOpenAISubclassTests(t *testing.T, newProvider func(core.LLMOptions) *OpenAI, tests []openAISubclassTest) {
	t.Helper()
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			captured := &capturedRequest{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				captured.method = r.Method
				captured.path = r.URL.Path
				captured.headers = r.Header.Clone()
				captured.body = decodeJSONMap(raw)
				if tc.stream {
					w.Header().Set("Content-Type", "text/event-stream")
					chunks := []string{
						`{"choices":[{"delta":{"content":"Hello"}}]}`,
						`{"choices":[{"delta":{"content":" world"}}]}`,
					}
					for _, chunk := range chunks {
						fmt.Fprintf(w, "data: %s\n\n", chunk)
					}
					return
				}
				w.Header().Set("Content-Type", "application/json")
				data, _ := json.Marshal(tc.responseJSON)
				_, _ = w.Write(data)
			}))
			defer server.Close()

			options := core.LLMOptions{APIKey: testAPIKey, Model: "gpt-4", APIBase: server.URL + "/"}
			if tc.responseJSON != nil && !tc.stream {
				options.Model = "text-embedding-ada-002"
			}
			llm := newProvider(options)
			llm.HTTPClient = server.Client()
			llm.UseOpenAIAdapterFor = []string{}
			tc.run(t, llm, server, captured)
		})
	}
}

// streamChatRequest 断言一次常见 streamChat 请求。
func assertStreamChatRequest(t *testing.T, captured *capturedRequest, apiBase string, expectedBody map[string]any) {
	t.Helper()
	if captured.method != "POST" {
		t.Fatalf("method = %s, want POST", captured.method)
	}
	if captured.path != "/chat/completions" {
		t.Fatalf("path = %s, want /chat/completions", captured.path)
	}
	if got := captured.headers.Get("Authorization"); got != "Bearer "+testAPIKey {
		t.Fatalf("Authorization = %q", got)
	}
	if got := captured.headers.Get("api-key"); got != testAPIKey {
		t.Fatalf("api-key = %q", got)
	}
	if got := captured.headers.Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q", got)
	}
	for key, want := range expectedBody {
		got, ok := captured.body[key]
		if !ok {
			t.Fatalf("body missing key %q: %v", key, captured.body)
		}
		gotJSON, _ := json.Marshal(got)
		wantJSON, _ := json.Marshal(want)
		if string(gotJSON) != string(wantJSON) {
			t.Fatalf("body[%q] = %s, want %s", key, gotJSON, wantJSON)
		}
	}
	_ = apiBase
}

func TestFireworksProviderContract(t *testing.T) {
	t.Run("provider 名正确", func(t *testing.T) {
		o := NewFireworks(core.LLMOptions{Model: "gpt-4"})
		if o.ProviderName() != "fireworks" {
			t.Fatalf("providerName = %q", o.ProviderName())
		}
	})

	t.Run("默认 API base 正确", func(t *testing.T) {
		o := NewFireworks(core.LLMOptions{Model: "gpt-4"})
		if o.APIBase != "https://api.fireworks.ai/inference/v1/" {
			t.Fatalf("apiBase = %q", o.APIBase)
		}
	})

	t.Run("模型名转换", func(t *testing.T) {
		o := NewFireworks(core.LLMOptions{Model: "gpt-4"})
		if got := o.ConvertModelName("starcoder-7b"); got != "accounts/fireworks/models/starcoder-7b" {
			t.Fatalf("convertModelName = %q", got)
		}
		if got := o.ConvertModelName("other"); got != "other" {
			t.Fatalf("convertModelName fallback = %q", got)
		}
	})

	t.Run("streamChat 发送合法请求并流式返回", func(t *testing.T) {
		var got string
		runOpenAISubclassTests(t, NewFireworksFromOptions, []openAISubclassTest{{
			name:   "streamChat",
			stream: true,
			run: func(t *testing.T, llm *OpenAI, _ *httptest.Server, captured *capturedRequest) {
				_, err := llm.StreamChat(context.Background(),
					[]core.ChatMessage{{Role: "user", Content: "hello"}},
					&core.LLMFullCompletionOptions{Model: "gpt-4"},
					nil,
					func(chunk core.ChatMessage) error {
						got += string(chunk.Content.(string))
						return nil
					})
				if err != nil {
					t.Fatalf("streamChat error: %v", err)
				}
				assertStreamChatRequest(t, captured, llm.APIBase, map[string]any{
					"model":      "gpt-4",
					"messages":   []any{map[string]any{"role": "user", "content": "hello"}},
					"stream":     true,
					"max_tokens": float64(2048),
				})
			},
		}})
		if got != "Hello world" {
			t.Fatalf("streamed = %q, want %q", got, "Hello world")
		}
	})
}

// NewFireworksFromOptions 是测试用的构造包装（与 provider 构造函数同语义）。
func NewFireworksFromOptions(options core.LLMOptions) *OpenAI {
	return NewFireworks(options)
}
