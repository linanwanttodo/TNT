// 文件用途：OpenAI 核心兼容基线与 core 子类共用请求构造测试（转自 TS test-utils/openai-test-utils）。
// 来源：core/llm/llms/OpenAI-compatible-core.vitest.ts
package llms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

const openAITestAPIKey = "test-key"

// openAIRewriteTransport 把任意主机的请求重定向到本地测试服务器，保留原始 URL 与头。
type openAIRewriteTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (t openAIRewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("X-Test-Original-URL", req.URL.String())
	clone.URL.Scheme = t.target.Scheme
	clone.URL.Host = t.target.Host
	return t.base.RoundTrip(clone)
}

type openAICapturedRequest struct {
	URL     string
	Method  string
	Headers http.Header
	Body    []byte
}

// openAIMockServer 按 SSE 流或 JSON 响应记录一次请求。
type openAIMockServer struct {
	server   *httptest.Server
	mu       sync.Mutex
	requests []openAICapturedRequest
}

func newMockLLMServer(t *testing.T, streamChunks []any, mockResponse any) *openAIMockServer {
	t.Helper()
	m := &openAIMockServer{}
	m.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		m.mu.Lock()
		originalURL := r.Header.Get("X-Test-Original-URL")
		r.Header.Del("X-Test-Original-URL")
		m.requests = append(m.requests, openAICapturedRequest{
			URL:     originalURL,
			Method:  r.Method,
			Headers: r.Header.Clone(),
			Body:    body,
		})
		m.mu.Unlock()
		if streamChunks != nil {
			w.Header().Set("Content-Type", "text/event-stream")
			for _, chunk := range streamChunks {
				payload, _ := json.Marshal(chunk)
				w.Write([]byte("data: " + string(payload) + "\n\n"))
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		payload, _ := json.Marshal(mockResponse)
		w.Write(payload)
	}))
	t.Cleanup(m.server.Close)
	return m
}

func (m *openAIMockServer) transport(t *testing.T) *http.Client {
	t.Helper()
	target, err := url.Parse(m.server.URL)
	if err != nil {
		t.Fatalf("parse server url: %v", err)
	}
	return &http.Client{Transport: openAIRewriteTransport{target: target, base: http.DefaultTransport}}
}

func (m *openAIMockServer) first(t *testing.T) openAICapturedRequest {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.requests) != 1 {
		t.Fatalf("expected exactly 1 request, got %d", len(m.requests))
	}
	return m.requests[0]
}

type openAIExpectedRequest struct {
	URL     string
	Method  string
	Headers map[string]string
	Body    string // JSON 文本
}

func assertOpenAICapturedRequest(t *testing.T, captured openAICapturedRequest, want openAIExpectedRequest) {
	t.Helper()
	if captured.URL != want.URL {
		t.Errorf("url = %s, want %s", captured.URL, want.URL)
	}
	if captured.Method != want.Method {
		t.Errorf("method = %s, want %s", captured.Method, want.Method)
	}
	for name, value := range want.Headers {
		if got := captured.Headers.Get(name); got != value {
			t.Errorf("header %s = %q, want %q", name, got, value)
		}
	}
	if want.Body != "" {
		var got any
		if err := json.Unmarshal(captured.Body, &got); err != nil {
			t.Fatalf("decode body %q: %v", string(captured.Body), err)
		}
		var expected any
		if err := json.Unmarshal([]byte(want.Body), &expected); err != nil {
			t.Fatalf("decode expected body: %v", err)
		}
		if !reflect.DeepEqual(got, expected) {
			t.Errorf("body = %s, want %s", string(captured.Body), want.Body)
		}
	}
}

// runOpenAIRequestTest 执行一次模型调用并断言发出的 HTTP 请求。
func runOpenAIRequestTest(
	t *testing.T,
	llm *OpenAI,
	method string,
	streamChunks []any,
	mockResponse any,
	call func(ctx context.Context, llm *OpenAI) error,
	want openAIExpectedRequest,
) {
	t.Helper()
	server := newMockLLMServer(t, streamChunks, mockResponse)
	llm.HTTPClient = server.transport(t)
	// 与 TS 测试一致：关闭 adapter 委托，走自建请求路径。
	llm.UseOpenAIAdapterFor = []string{}
	if err := call(context.Background(), llm); err != nil {
		t.Fatalf("call failed: %v", err)
	}
	assertOpenAICapturedRequest(t, server.first(t), want)
}

// 标准流式响应块。
func openAIHelloWorldStream() []any {
	return []any{
		map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": "Hello"}}}},
		map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": " world"}}}},
	}
}

func openAIExpectedHeaders() map[string]string {
	return map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + openAITestAPIKey,
		"api-key":       openAITestAPIKey,
	}
}

func drainChat(t *testing.T, llm *OpenAI, messages []core.ChatMessage, options *core.LLMFullCompletionOptions) {
	t.Helper()
	if _, err := llm.StreamChat(context.Background(), messages, options, nil, func(core.ChatMessage) error { return nil }); err != nil {
		t.Fatalf("streamChat failed: %v", err)
	}
}

func TestOpenAIBaseStreamChatRequest(t *testing.T) {
	llm := NewOpenAI(core.LLMOptions{
		APIKey:  openAITestAPIKey,
		Model:   "gpt-4",
		APIBase: "https://api.openai.com/v1/",
	})
	runOpenAIRequestTest(t, llm, "streamChat", openAIHelloWorldStream(), nil,
		func(ctx context.Context, llm *OpenAI) error {
			_, err := llm.StreamChat(ctx, []core.ChatMessage{{Role: "user", Content: "hello"}}, &core.LLMFullCompletionOptions{}, nil, func(core.ChatMessage) error { return nil })
			return err
		},
		openAIExpectedRequest{
			URL:     "https://api.openai.com/v1/chat/completions",
			Method:  http.MethodPost,
			Headers: openAIExpectedHeaders(),
			Body: `{
				"model": "gpt-4",
				"messages": [{"role": "user", "content": "hello"}],
				"stream": true,
				"max_tokens": 2048
			}`,
		})
}

// openAISubclassSpec 对应 TS 的 OpenAISubclassConfig。
type openAISubclassSpec struct {
	providerName                 string
	constructor                  func(core.LLMOptions) *OpenAI
	defaultAPIBase               string
	customStreamCompleteEndpoint string
	customEmbeddingsURL          string
	customEmbeddingsHeaders      map[string]string
	customEmbeddingsBody         string
	customBodyJSON               string
}

func openAIFromTogether(o core.LLMOptions) *OpenAI   { return NewTogether(o).OpenAI }
func openAIFromOpenRouter(o core.LLMOptions) *OpenAI { return NewOpenRouter(o).OpenAI }
func openAIFromMistral(o core.LLMOptions) *OpenAI    { return NewMistral(o).OpenAI }
func openAIFromNvidia(o core.LLMOptions) *OpenAI     { return NewNvidia(o).OpenAI }
func openAIFromXAI(o core.LLMOptions) *OpenAI        { return NewXAI(o).OpenAI }

// assertOpenAISubclassRequests 复刻 createOpenAISubclassTests 的请求断言。
func assertOpenAISubclassRequests(t *testing.T, cfg openAISubclassSpec) {
	t.Helper()
	t.Run(cfg.providerName, func(t *testing.T) {
		t.Run("provider name", func(t *testing.T) {
			llm := cfg.constructor(core.LLMOptions{})
			if llm.ProviderName() != cfg.providerName {
				t.Errorf("providerName = %s, want %s", llm.ProviderName(), cfg.providerName)
			}
		})
		if cfg.defaultAPIBase != "" {
			t.Run("default api base", func(t *testing.T) {
				llm := cfg.constructor(core.LLMOptions{})
				if llm.APIBase != cfg.defaultAPIBase {
					t.Errorf("apiBase = %s, want %s", llm.APIBase, cfg.defaultAPIBase)
				}
			})
		}
		apiBase := cfg.defaultAPIBase
		if apiBase == "" {
			apiBase = "https://api.openai.com/v1/"
		}
		extraBody := ""
		if cfg.customBodyJSON != "" {
			extraBody = ", " + cfg.customBodyJSON
		}

		streamBody := `{
			"model": "gpt-4",
			"messages": [{"role": "user", "content": "hello"}],
			"stream": true,
			"max_tokens": 2048` + extraBody + `}`

		t.Run("streamChat request", func(t *testing.T) {
			llm := cfg.constructor(core.LLMOptions{APIKey: openAITestAPIKey, Model: "gpt-4", APIBase: apiBase})
			runOpenAIRequestTest(t, llm, "streamChat", openAIHelloWorldStream(), nil,
				func(ctx context.Context, llm *OpenAI) error {
					_, err := llm.StreamChat(ctx, []core.ChatMessage{{Role: "user", Content: "hello"}}, &core.LLMFullCompletionOptions{}, nil, func(core.ChatMessage) error { return nil })
					return err
				},
				openAIExpectedRequest{
					URL:     apiBase + "chat/completions",
					Method:  http.MethodPost,
					Headers: openAIExpectedHeaders(),
					Body:    streamBody,
				})
		})

		t.Run("chat request", func(t *testing.T) {
			llm := cfg.constructor(core.LLMOptions{APIKey: openAITestAPIKey, Model: "gpt-4", APIBase: apiBase})
			runOpenAIRequestTest(t, llm, "chat", openAIHelloWorldStream(), nil,
				func(ctx context.Context, llm *OpenAI) error {
					_, err := llm.Chat(ctx, []core.ChatMessage{{Role: "user", Content: "hello"}}, &core.LLMFullCompletionOptions{})
					return err
				},
				openAIExpectedRequest{
					URL:     apiBase + "chat/completions",
					Method:  http.MethodPost,
					Headers: openAIExpectedHeaders(),
					Body:    streamBody,
				})
		})

		t.Run("streamComplete request", func(t *testing.T) {
			llm := cfg.constructor(core.LLMOptions{APIKey: openAITestAPIKey, Model: "gpt-4", APIBase: apiBase})
			endpoint := "chat/completions"
			body := `{
				"model": "gpt-4",
				"messages": [{"role": "user", "content": "Hello"}],
				"stream": true,
				"max_tokens": 2048` + extraBody + `}`
			if cfg.customStreamCompleteEndpoint == "completions" {
				endpoint = "completions"
				body = `{
					"model": "gpt-4",
					"prompt": "Hello",
					"stream": true,
					"max_tokens": 2048` + extraBody + `}`
			}
			runOpenAIRequestTest(t, llm, "streamComplete", openAIHelloWorldStream(), nil,
				func(ctx context.Context, llm *OpenAI) error {
					_, err := llm.StreamComplete(ctx, "Hello", &core.LLMFullCompletionOptions{}, func(string) error { return nil })
					return err
				},
				openAIExpectedRequest{
					URL:     apiBase + endpoint,
					Method:  http.MethodPost,
					Headers: openAIExpectedHeaders(),
					Body:    body,
				})
		})

		t.Run("complete request", func(t *testing.T) {
			llm := cfg.constructor(core.LLMOptions{APIKey: openAITestAPIKey, Model: "gpt-4", APIBase: apiBase})
			runOpenAIRequestTest(t, llm, "complete", openAIHelloWorldStream(), nil,
				func(ctx context.Context, llm *OpenAI) error {
					_, err := llm.Complete(ctx, "Hello", &core.LLMFullCompletionOptions{})
					return err
				},
				openAIExpectedRequest{
					URL:     apiBase + "chat/completions",
					Method:  http.MethodPost,
					Headers: openAIExpectedHeaders(),
					Body: `{
						"model": "gpt-4",
						"messages": [{"role": "user", "content": "Hello"}],
						"stream": true,
						"max_tokens": 2048` + extraBody + `}`,
				})
		})

		t.Run("embeddings request", func(t *testing.T) {
			llm := cfg.constructor(core.LLMOptions{APIKey: openAITestAPIKey, Model: "text-embedding-ada-002", APIBase: apiBase})
			headers := openAIExpectedHeaders()
			if cfg.customEmbeddingsHeaders != nil {
				headers = cfg.customEmbeddingsHeaders
			}
			body := `{"input": ["Hello", "World"], "model": "text-embedding-ada-002"}`
			if cfg.customEmbeddingsBody != "" {
				body = cfg.customEmbeddingsBody
			}
			embedURL := apiBase + "embeddings"
			if cfg.customEmbeddingsURL != "" {
				embedURL = cfg.customEmbeddingsURL
			}
			runOpenAIRequestTest(t, llm, "embed",
				nil,
				map[string]any{"data": []any{
					map[string]any{"embedding": []any{0.1, 0.2, 0.3}},
					map[string]any{"embedding": []any{0.4, 0.5, 0.6}},
				}},
				func(ctx context.Context, llm *OpenAI) error {
					_, err := llm.Embed(ctx, []string{"Hello", "World"})
					return err
				},
				openAIExpectedRequest{
					URL:     embedURL,
					Method:  http.MethodPost,
					Headers: headers,
					Body:    body,
				})
		})
	})
}

func TestOpenAICompatibleCoreProviders(t *testing.T) {
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "groq",
		constructor:    NewGroq,
		defaultAPIBase: "https://api.groq.com/openai/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "fireworks",
		constructor:    NewFireworks,
		defaultAPIBase: "https://api.fireworks.ai/inference/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:                 "together",
		constructor:                  openAIFromTogether,
		defaultAPIBase:               "https://api.together.xyz/v1/",
		customStreamCompleteEndpoint: "completions",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "deepseek",
		constructor:    NewDeepseek,
		defaultAPIBase: "https://api.deepseek.com/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "openrouter",
		constructor:    openAIFromOpenRouter,
		defaultAPIBase: "https://openrouter.ai/api/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "xAI",
		constructor:    openAIFromXAI,
		defaultAPIBase: "https://api.x.ai/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "mistral",
		constructor:    openAIFromMistral,
		defaultAPIBase: "https://api.mistral.ai/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "lmstudio",
		constructor:    NewLMStudio,
		defaultAPIBase: "http://localhost:1234/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "cerebras",
		constructor:    NewCerebras,
		defaultAPIBase: "https://api.cerebras.ai/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:        "deepinfra",
		constructor:         NewDeepInfra,
		defaultAPIBase:      "https://api.deepinfra.com/v1/openai/",
		customEmbeddingsURL: "https://api.deepinfra.com/v1/inference/text-embedding-ada-002",
		customEmbeddingsHeaders: map[string]string{
			"Authorization": "bearer " + openAITestAPIKey,
		},
		customEmbeddingsBody: `{"inputs": ["Hello", "World"]}`,
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "nvidia",
		constructor:    openAIFromNvidia,
		defaultAPIBase: "https://integrate.api.nvidia.com/v1/",
		customEmbeddingsHeaders: map[string]string{
			"Authorization": "Bearer " + openAITestAPIKey,
			"Content-Type":  "application/json",
		},
		customEmbeddingsBody: `{
			"input": ["Hello", "World"],
			"model": "text-embedding-ada-002",
			"input_type": "passage",
			"truncate": "END"
		}`,
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "cometapi",
		constructor:    NewCometAPI,
		defaultAPIBase: "https://api.cometapi.com/v1/",
	})
}

// 保证 strings 包在测试文件里被使用（错误信息拼接）。
var _ = strings.TrimSpace
