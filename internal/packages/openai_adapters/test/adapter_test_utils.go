// 本文件：适配器请求行为测试的公共夹具——用 httptest 服务器替换 fetch，
// 断言实际发出的 URL/方法/请求头/请求体。
// 来源：packages/openai-adapters/src/test/adapter-test-utils.ts
package test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// ExpectedRequest 是对一次适配器请求的期望。
type ExpectedRequest struct {
	Path    string
	Method  string
	Headers map[string]string
	Body    any
}

// CapturedRequest 是测试服务器收到的请求。
type CapturedRequest struct {
	Method  string
	Path    string
	Headers http.Header
	Body    map[string]any
}

// AdapterTestCase 描述一次适配器调用测试。
type AdapterTestCase struct {
	Config          openai_adapters.LLMConfig
	Call            func(ctx context.Context, api apis.BaseLlmApi) error
	ExpectedRequest ExpectedRequest
	MockResponse    any
	MockStream      []any
}

// rewriteBase 把配置里的 apiBase 指向测试服务器，保留原路径前缀。
func rewriteBase(apiBase, serverURL string) string {
	if apiBase == "" {
		return serverURL + "/"
	}
	parsed, err := url.Parse(apiBase)
	if err != nil {
		return serverURL + "/"
	}
	path := parsed.Path
	if path == "" {
		path = "/"
	}
	return serverURL + path
}

// RunAdapterTest 用 mock 服务器跑一次适配器调用，并断言请求形状。
func RunAdapterTest(t *testing.T, tc AdapterTestCase) {
	t.Helper()

	captured := make([]CapturedRequest, 0, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		captured = append(captured, CapturedRequest{
			Method:  r.Method,
			Path:    r.URL.Path,
			Headers: r.Header.Clone(),
			Body:    body,
		})
		if len(tc.MockStream) > 0 {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			for _, chunk := range tc.MockStream {
				if s, ok := chunk.(string); ok {
					_, _ = io.WriteString(w, "data: "+s+"\n\n")
					continue
				}
				rawChunk, _ := json.Marshal(chunk)
				_, _ = io.WriteString(w, "data: "+string(rawChunk)+"\n\n")
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		rawResponse, _ := json.Marshal(tc.MockResponse)
		_, _ = w.Write(rawResponse)
	}))
	defer server.Close()

	config := tc.Config
	config.APIBase = rewriteBase(config.APIBase, server.URL)
	api := openai_adapters.ConstructLlmAPI(config)
	if api == nil {
		t.Fatalf("constructLlmApi 返回 nil（provider=%s）", config.Provider)
	}

	if err := tc.Call(context.Background(), api); err != nil {
		t.Fatalf("适配器调用失败：%v", err)
	}

	if len(captured) != 1 {
		t.Fatalf("请求次数 = %d，期望 1", len(captured))
	}
	actual := captured[0]
	if tc.ExpectedRequest.Method != "" && actual.Method != tc.ExpectedRequest.Method {
		t.Fatalf("方法 = %s，期望 %s", actual.Method, tc.ExpectedRequest.Method)
	}
	if tc.ExpectedRequest.Path != "" && actual.Path != tc.ExpectedRequest.Path {
		t.Fatalf("路径 = %s，期望 %s", actual.Path, tc.ExpectedRequest.Path)
	}
	for key, expected := range tc.ExpectedRequest.Headers {
		if got := actual.Headers.Get(key); got != expected {
			t.Fatalf("请求头 %s = %q，期望 %q", key, got, expected)
		}
	}
	if tc.ExpectedRequest.Body != nil {
		expectedRaw, _ := json.Marshal(tc.ExpectedRequest.Body)
		var expectedBody any
		_ = json.Unmarshal(expectedRaw, &expectedBody)
		var actualBody any
		actualRaw, _ := json.Marshal(actual.Body)
		_ = json.Unmarshal(actualRaw, &actualBody)
		if !reflect.DeepEqual(actualBody, expectedBody) {
			t.Fatalf("请求体不符：\n实际：%s\n期望：%s", actualRaw, expectedRaw)
		}
	}
}

// CreateAdapterTestsOptions 是通用适配器测试集的参数。
type CreateAdapterTestsOptions struct {
	ProviderName      string
	Config            openai_adapters.LLMConfig
	ExpectedAPIBase   string
	CustomHeaders     map[string]string
	CustomBodyOptions map[string]any
}

// CreateAdapterTests 跑一组通用适配器请求测试（非流式对话、流式对话、向量化）。
func CreateAdapterTests(t *testing.T, options CreateAdapterTestsOptions) {
	t.Helper()
	basePath := ""
	if parsed, err := url.Parse(options.ExpectedAPIBase); err == nil {
		basePath = strings.TrimRight(parsed.Path, "/")
	}
	withCustomBody := func(body map[string]any) map[string]any {
		for k, v := range options.CustomBodyOptions {
			body[k] = v
		}
		return body
	}

	t.Run(options.ProviderName+"/构造", func(t *testing.T) {
		if api := openai_adapters.ConstructLlmAPI(options.Config); api == nil {
			t.Fatalf("constructLlmApi 返回 nil")
		}
	})

	t.Run(options.ProviderName+"/chatCompletionNonStream", func(t *testing.T) {
		RunAdapterTest(t, AdapterTestCase{
			Config: options.Config,
			Call: func(ctx context.Context, api apis.BaseLlmApi) error {
				_, err := api.ChatCompletionNonStream(ctx, apis.ChatCompletionCreateParams{
					Model:    "gpt-4",
					Messages: []apis.ChatCompletionMessageParam{{Role: "user", Content: "hello"}},
				})
				return err
			},
			ExpectedRequest: ExpectedRequest{
				Path:    basePath + "/chat/completions",
				Method:  http.MethodPost,
				Headers: options.CustomHeaders,
				Body: withCustomBody(map[string]any{
					"model":    "gpt-4",
					"messages": []any{map[string]any{"role": "user", "content": "hello"}},
				}),
			},
			MockResponse: map[string]any{
				"id": "test-id", "object": "chat.completion", "created": 1234567890, "model": "gpt-4",
				"choices": []any{map[string]any{
					"index": 0,
					"message": map[string]any{
						"role": "assistant", "content": "Hello! How can I help you today?",
					},
					"finish_reason": "stop",
				}},
				"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 15, "total_tokens": 25},
			},
		})
	})

	t.Run(options.ProviderName+"/chatCompletionStream", func(t *testing.T) {
		RunAdapterTest(t, AdapterTestCase{
			Config: options.Config,
			Call: func(ctx context.Context, api apis.BaseLlmApi) error {
				stream := api.ChatCompletionStream(ctx, apis.ChatCompletionCreateParams{
					Model:    "gpt-4",
					Messages: []apis.ChatCompletionMessageParam{{Role: "user", Content: "hello"}},
					Stream:   true,
				})
				for range stream.Ch {
				}
				return stream.ReadErr()
			},
			ExpectedRequest: ExpectedRequest{
				Path:    basePath + "/chat/completions",
				Method:  http.MethodPost,
				Headers: options.CustomHeaders,
				Body: withCustomBody(map[string]any{
					"model":          "gpt-4",
					"messages":       []any{map[string]any{"role": "user", "content": "hello"}},
					"stream":         true,
					"stream_options": map[string]any{"include_usage": true},
				}),
			},
			MockStream: []any{
				map[string]any{
					"id": "test-id", "object": "chat.completion.chunk", "created": 1234567890, "model": "gpt-4",
					"choices": []any{map[string]any{
						"index": 0, "delta": map[string]any{"content": "Hello"}, "finish_reason": nil,
					}},
				},
				map[string]any{
					"id": "test-id", "object": "chat.completion.chunk", "created": 1234567890, "model": "gpt-4",
					"choices": []any{map[string]any{
						"index": 0, "delta": map[string]any{"content": " world"}, "finish_reason": nil,
					}},
				},
			},
		})
	})

	t.Run(options.ProviderName+"/embed", func(t *testing.T) {
		RunAdapterTest(t, AdapterTestCase{
			Config: options.Config,
			Call: func(ctx context.Context, api apis.BaseLlmApi) error {
				_, err := api.Embed(ctx, apis.EmbeddingCreateParams{
					Model: "text-embedding-ada-002",
					Input: []string{"Hello", "World"},
				})
				return err
			},
			ExpectedRequest: ExpectedRequest{
				Path:    basePath + "/embeddings",
				Method:  http.MethodPost,
				Headers: options.CustomHeaders,
				// TS 侧 encoding_format: base64 由 openai SDK 默认补上，Go 适配器原样转发，
				// 故这里不要求该字段。
				Body: withCustomBody(map[string]any{
					"model": "text-embedding-ada-002",
					"input": []string{"Hello", "World"},
				}),
			},
			MockResponse: map[string]any{
				"object": "list",
				"data": []any{
					map[string]any{"object": "embedding", "embedding": []float64{0.1, 0.2, 0.3}, "index": 0},
					map[string]any{"object": "embedding", "embedding": []float64{0.4, 0.5, 0.6}, "index": 1},
				},
				"model": "text-embedding-ada-002",
				"usage": map[string]any{"prompt_tokens": 6, "total_tokens": 6},
			},
		})
	})
}
