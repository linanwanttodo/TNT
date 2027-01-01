// 文件用途：Cohere provider 测试（请求 URL/头/体与流式事件解析）。
// 来源：core/llm/llms/Cohere.vitest.ts
package llms

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
)

const cohereImageDataURL = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mMsKL5ZDwAFVAI9A6eNqwAAAABJRU5ErkJggg=="

func ptrBool(v bool) *bool { return &v }

type cohereCapture struct {
	url     string
	method  string
	headers http.Header
	body    map[string]any
}

func runCohereCase(t *testing.T, options llm.LLMOptions, completionOptions core.CompletionOptions, messages []core.ChatMessage, stream []string) (*cohereCapture, []core.ChatMessage) {
	t.Helper()
	capture := &cohereCapture{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		capture.url = r.URL.String()
		capture.method = r.Method
		capture.headers = r.Header.Clone()
		capture.body = decodeJSONMap(raw)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, chunk := range stream {
			fmt.Fprintf(w, "data: %s\n\n", chunk)
		}
	}))
	defer server.Close()

	options.APIKey = testAPIKey
	options.APIBase = server.URL + "/"
	cohere := NewCohere(options)
	cohere.HTTPClient = server.Client()

	var emitted []core.ChatMessage
	err := func() error {
		_, err := cohere.StreamChat(context.Background(), messages, &core.LLMFullCompletionOptions{
			Model:                 completionOptions.Model,
			BaseCompletionOptions: completionOptions.BaseCompletionOptions,
		}, nil, func(chunk core.ChatMessage) error {
			emitted = append(emitted, chunk)
			return nil
		})
		return err
	}()
	if err != nil {
		t.Fatalf("streamChat error: %v", err)
	}
	return capture, emitted
}

func assertCohereRequestBody(t *testing.T, capture *cohereCapture, expected map[string]any) {
	t.Helper()
	if capture.method != "POST" {
		t.Fatalf("method = %s, want POST", capture.method)
	}
	if want := "/chat"; capture.url != want {
		t.Fatalf("url = %s, want %s", capture.url, want)
	}
	if got := capture.headers.Get("Authorization"); got != "Bearer "+testAPIKey {
		t.Fatalf("Authorization = %q", got)
	}
	if got := capture.headers.Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q", got)
	}
	expectedJSON, _ := json.Marshal(expected)
	actualJSON, _ := json.Marshal(capture.body)
	if string(expectedJSON) != string(actualJSON) {
		t.Fatalf("body mismatch:\n got: %s\nwant: %s", actualJSON, expectedJSON)
	}
}

func TestCohereProviderContract(t *testing.T) {
	basicStream := []string{
		`{"id":"94e3907b-d214-475e-a53f-ae81c76b6e43","type":"message-start","delta":{"message":{"role":"assistant","content":[],"tool_plan":"","tool_calls":[],"citations":[]}}}`,
		`{"type":"content-start","index":0,"delta":{"message":{"content":{"type":"text","text":""}}}}`,
		`{"type":"content-delta","index":0,"delta":{"message":{"content":{"text":"Hello!"}}}}`,
		`{"type":"content-delta","index":0,"delta":{"message":{"content":{"text":" How can I help you today?"}}}}`,
		`{"type":"content-end","index":0}`,
		`{"type":"message-end","delta":{"finish_reason":"COMPLETE"}}`,
	}
	baseOptions := llm.LLMOptions{Model: "command-a-03-2025"}

	t.Run("streamChat 发送合法请求", func(t *testing.T) {
		capture, emitted := runCohereCase(t, baseOptions, core.CompletionOptions{Model: "command-a-03-2025"},
			[]core.ChatMessage{{Role: "user", Content: "hello"}}, basicStream)
		assertCohereRequestBody(t, capture, map[string]any{
			"model":      "command-a-03-2025",
			"max_tokens": float64(8192),
			"messages":   []any{map[string]any{"role": "user", "content": "hello"}},
			"stream":     true,
			"thinking":   map[string]any{"type": "disabled"},
		})
		if len(emitted) != 2 || emitted[0].Content != "Hello!" || emitted[1].Content != " How can I help you today?" {
			t.Fatalf("emitted = %#v", emitted)
		}
	})

	t.Run("streamChat 带 tool call 消息", func(t *testing.T) {
		messages := []core.ChatMessage{
			{Role: "user", Content: "What's the weather in New York?"},
			{Role: "thinking", Content: "I will look up the weather in New York"},
			{Role: "assistant", Content: " ", ToolCalls: []core.ToolCallDelta{{
				ID: "get_weather_qm3vz6v54dmw", Type: "function",
				Function: &core.ToolCallFunction{Name: "get_weather", Arguments: `{"location": "New York"}`},
			}}},
			{Role: "tool", Content: "Sunny", ToolCallID: "get_weather_qm3vz6v54dmw"},
		}
		capture, _ := runCohereCase(t, baseOptions, core.CompletionOptions{Model: "command-a-03-2025"}, messages, basicStream)
		assertCohereRequestBody(t, capture, map[string]any{
			"model":      "command-a-03-2025",
			"max_tokens": float64(8192),
			"messages": []any{
				map[string]any{"role": "user", "content": "What's the weather in New York?"},
				map[string]any{
					"role": "assistant",
					"content": []any{
						map[string]any{"type": "thinking", "thinking": "I will look up the weather in New York"},
					},
					"tool_calls": []any{
						map[string]any{
							"id": "get_weather_qm3vz6v54dmw", "type": "function",
							"function": map[string]any{"name": "get_weather", "arguments": `{"location": "New York"}`},
						},
					},
				},
				map[string]any{"role": "tool", "content": "Sunny", "tool_call_id": "get_weather_qm3vz6v54dmw"},
			},
			"stream":   true,
			"thinking": map[string]any{"type": "disabled"},
		})
	})

	t.Run("streamChat 带图片", func(t *testing.T) {
		messages := []core.ChatMessage{{Role: "user", Content: []core.MessagePart{
			{Type: "text", Text: "hello"},
			{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: cohereImageDataURL}},
		}}}
		options := llm.LLMOptions{Model: "command-a-vision-07-2025"}
		capture, _ := runCohereCase(t, options, core.CompletionOptions{Model: "command-a-vision-07-2025"}, messages, basicStream)
		assertCohereRequestBody(t, capture, map[string]any{
			"model":      "command-a-vision-07-2025",
			"max_tokens": float64(8192),
			"messages": []any{map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{"type": "text", "text": "hello"},
					map[string]any{"type": "image_url", "image_url": map[string]any{"url": cohereImageDataURL}},
				},
			}},
			"stream":   true,
			"thinking": map[string]any{"type": "disabled"},
		})
	})

	t.Run("streamChat 带 system 消息", func(t *testing.T) {
		messages := []core.ChatMessage{
			{Role: "system", Content: "You are a helpful assistant."},
			{Role: "user", Content: "Hello!"},
		}
		capture, _ := runCohereCase(t, baseOptions, core.CompletionOptions{Model: "command-a-03-2025"}, messages, basicStream)
		assertCohereRequestBody(t, capture, map[string]any{
			"model":      "command-a-03-2025",
			"max_tokens": float64(8192),
			"messages": []any{
				map[string]any{"role": "system", "content": "You are a helpful assistant."},
				map[string]any{"role": "user", "content": "Hello!"},
			},
			"stream":   true,
			"thinking": map[string]any{"type": "disabled"},
		})
	})

	t.Run("streamChat 关闭思考模式时禁用 thinking", func(t *testing.T) {
		options := llm.LLMOptions{Model: "command-a-reasoning-08-2025"}
		capture, _ := runCohereCase(t, options, core.CompletionOptions{Model: "command-a-reasoning-08-2025"},
			[]core.ChatMessage{{Role: "user", Content: "What's the weather in New York?"}}, basicStream)
		if got := capture.body["thinking"]; !reflect.DeepEqual(got, map[string]any{"type": "disabled"}) {
			t.Fatalf("thinking = %v", got)
		}
		if got := capture.body["max_tokens"]; got != float64(32768) {
			t.Fatalf("max_tokens = %v, want 32768", got)
		}
	})

	t.Run("streamChat 开启思考模式时传入 thinking enabled", func(t *testing.T) {
		options := llm.LLMOptions{
			Model: "command-a-reasoning-08-2025",
			CompletionOptions: &core.CompletionOptions{
				Model: "command-a-reasoning-08-2025",
				BaseCompletionOptions: core.BaseCompletionOptions{
					Reasoning: ptrBool(true),
				},
			},
		}
		capture, _ := runCohereCase(t, options, core.CompletionOptions{Model: "command-a-reasoning-08-2025"},
			[]core.ChatMessage{{Role: "user", Content: "What's the weather in New York?"}}, basicStream)
		if got := capture.body["thinking"]; !reflect.DeepEqual(got, map[string]any{"type": "enabled"}) {
			t.Fatalf("thinking = %v", got)
		}
	})

	t.Run("自定义 max tokens", func(t *testing.T) {
		capture, _ := runCohereCase(t, baseOptions, core.CompletionOptions{Model: "command-a-03-2025", BaseCompletionOptions: core.BaseCompletionOptions{MaxTokens: ptrInt(1000)}},
			[]core.ChatMessage{{Role: "user", Content: "hello"}}, basicStream)
		assertCohereRequestBody(t, capture, map[string]any{
			"model":      "command-a-03-2025",
			"max_tokens": float64(1000),
			"messages":   []any{map[string]any{"role": "user", "content": "hello"}},
			"stream":     true,
			"thinking":   map[string]any{"type": "disabled"},
		})
	})
}
