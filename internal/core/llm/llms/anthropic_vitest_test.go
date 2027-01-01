// 文件用途：Anthropic provider 的等价测试（请求体/请求头、system、工具、max tokens、缺 key 报错）。
// 来源：core/llm/llms/Anthropic.vitest.ts
package llms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
)

type anthropicCapturedRequest struct {
	URL     string
	Method  string
	Headers map[string]string
	Body    map[string]any
}

type anthropicCaptureTransport struct {
	request  anthropicCapturedRequest
	requests int
	stream   []string
}

func (c *anthropicCaptureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	c.requests++
	raw, _ := io.ReadAll(req.Body)
	body := map[string]any{}
	_ = json.Unmarshal(raw, &body)
	headers := map[string]string{}
	for name, values := range req.Header {
		if len(values) > 0 {
			headers[strings.ToLower(name)] = values[0]
		}
	}
	c.request = anthropicCapturedRequest{URL: req.URL.String(), Method: req.Method, Headers: headers, Body: body}
	var payload strings.Builder
	for _, chunk := range c.stream {
		payload.WriteString("data: " + chunk + "\n\n")
	}
	return &http.Response{
		StatusCode: 200,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(payload.String())),
		Request:    req,
	}, nil
}

func newTestAnthropicClient(apiKey string, transport *anthropicCaptureTransport) *Anthropic {
	anthropic := NewAnthropic(llm.LLMOptions{
		APIKey:  apiKey,
		Model:   "claude-sonnet-4-5",
		APIBase: "https://api.anthropic.com/v1/",
	})
	anthropic.HTTPClient = &http.Client{Transport: transport}
	return anthropic
}

func TestAnthropicStreamChatRequest(t *testing.T) {
	const apiKey = "test-key"
	stream := []string{
		`{"type": "content_block_delta", "delta": {"type": "text_delta", "text": "Hello! How can I help you today?"}}`,
		`{"type": "content_block_stop"}`,
	}

	t.Run("streamChat sends a valid request", func(t *testing.T) {
		transport := &anthropicCaptureTransport{stream: stream}
		anthropic := newTestAnthropicClient(apiKey, transport)
		_, err := anthropic.Chat(context.Background(), []core.ChatMessage{{Role: "user", Content: "hello"}}, &core.LLMFullCompletionOptions{})
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if transport.requests != 1 {
			t.Fatalf("fetch called %d times", transport.requests)
		}
		req := transport.request
		if req.URL != "https://api.anthropic.com/v1/messages" || req.Method != http.MethodPost {
			t.Fatalf("request = %s %s", req.Method, req.URL)
		}
		for name, want := range map[string]string{
			"content-type":      "application/json",
			"accept":            "application/json",
			"anthropic-version": "2023-06-01",
			"x-api-key":         apiKey,
		} {
			if req.Headers[name] != want {
				t.Errorf("header %s = %q, want %q", name, req.Headers[name], want)
			}
		}
		if req.Body["model"] != "claude-sonnet-4-5" || req.Body["max_tokens"] != float64(8192) || req.Body["stream"] != true {
			t.Errorf("body = %+v", req.Body)
		}
		if req.Body["system"] != "" {
			t.Errorf("system = %v, want empty", req.Body["system"])
		}
		messages, _ := req.Body["messages"].([]any)
		if len(messages) != 1 {
			t.Fatalf("messages = %+v", req.Body["messages"])
		}
		first, _ := messages[0].(map[string]any)
		content, _ := first["content"].([]any)
		if first["role"] != "user" || len(content) != 1 || content[0].(map[string]any)["text"] != "hello" {
			t.Errorf("messages = %+v", messages)
		}
	})

	t.Run("handles system message", func(t *testing.T) {
		transport := &anthropicCaptureTransport{stream: stream}
		anthropic := newTestAnthropicClient(apiKey, transport)
		_, err := anthropic.Chat(context.Background(), []core.ChatMessage{
			{Role: "system", Content: "You are a helpful assistant."},
			{Role: "user", Content: "Hello!"},
		}, &core.LLMFullCompletionOptions{})
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if transport.request.Body["system"] != "You are a helpful assistant." {
			t.Errorf("system = %v", transport.request.Body["system"])
		}
	})

	t.Run("handles custom max tokens", func(t *testing.T) {
		transport := &anthropicCaptureTransport{stream: stream}
		anthropic := newTestAnthropicClient(apiKey, transport)
		maxTokens := 1000
		_, err := anthropic.Chat(context.Background(), []core.ChatMessage{{Role: "user", Content: "hello"}},
			&core.LLMFullCompletionOptions{BaseCompletionOptions: core.BaseCompletionOptions{MaxTokens: &maxTokens}})
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if transport.request.Body["max_tokens"] != float64(1000) {
			t.Errorf("max_tokens = %v", transport.request.Body["max_tokens"])
		}
	})

	t.Run("handles tool calls", func(t *testing.T) {
		transport := &anthropicCaptureTransport{stream: []string{
			`{"type": "content_block_start", "content_block": {"type": "tool_use", "id": "toolu_1", "name": "get_weather"}}`,
			`{"type": "content_block_delta", "delta": {"type": "input_json_delta", "partial_json": "{\"location\": \"New York\""}}`,
			`{"type": "content_block_stop"}`,
		}}
		anthropic := newTestAnthropicClient(apiKey, transport)
		tools := []core.Tool{{
			Type: "function",
			Function: core.ToolFunction{
				Name:        "get_weather",
				Description: "Get the current weather",
				Parameters: map[string]any{
					"type":       "object",
					"properties": map[string]any{"location": map[string]any{"type": "string"}},
					"required":   []string{"location"},
				},
			},
		}}
		_, err := anthropic.Chat(context.Background(), []core.ChatMessage{{Role: "user", Content: "What's the weather in New York?"}},
			&core.LLMFullCompletionOptions{BaseCompletionOptions: core.BaseCompletionOptions{Tools: tools}})
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		encoded, _ := json.Marshal(transport.request.Body["tools"])
		if !strings.Contains(string(encoded), `"name":"get_weather"`) || !strings.Contains(string(encoded), `"input_schema"`) {
			t.Errorf("tools = %s", encoded)
		}
	})

	t.Run("throws when the API key is missing", func(t *testing.T) {
		transport := &anthropicCaptureTransport{}
		anthropic := newTestAnthropicClient("", transport)
		_, err := anthropic.Chat(context.Background(), []core.ChatMessage{{Role: "user", Content: "hello"}}, &core.LLMFullCompletionOptions{})
		if err == nil || err.Error() != "Request not sent. You have an Anthropic model configured in your config.yaml, but the API key is not set." {
			t.Fatalf("err = %v", err)
		}
		if transport.requests != 0 {
			t.Fatalf("no request should be sent")
		}
	})
}

// ConvertArgs 不得把未设置的可选项（nil 指针）序列化成 JSON null。
func TestAnthropicConvertArgsOmitsUnsetOptionalFields(t *testing.T) {
	a := NewAnthropic(core.LLMOptions{Model: "claude-sonnet-4-6", APIKey: "k"})
	args := a.ConvertArgs(core.CompletionOptions{Model: "claude-sonnet-4-6"})
	for _, key := range []string{"top_k", "top_p", "temperature", "stop_sequences"} {
		if _, present := args[key]; present {
			t.Errorf("ConvertArgs set %q to %v, want omitted", key, args[key])
		}
	}
	if _, ok := args["max_tokens"]; !ok {
		t.Error("ConvertArgs missing max_tokens default")
	}
}
