// 文件用途：LLM 预取校验（非法工具调用参数在 Anthropic 请求体中被清空为空对象）。
// 来源：core/llm/llm-pre-fetch.vitest.ts
package llm_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/llm/llms"
)

const invalidToolCallArg = `{"name": "Ali`

type captureTransport struct {
	body string
}

func (c *captureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	raw, _ := io.ReadAll(req.Body)
	c.body = string(raw)
	return &http.Response{
		StatusCode: 200,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader("data: [DONE]\n\n")),
		Request:    req,
	}, nil
}

func invalidToolCallMessages() []core.ChatMessage {
	return []core.ChatMessage{
		{Role: "user", Content: "Call the say_hello tool"},
		{
			Role:    "assistant",
			Content: "",
			ToolCalls: []core.ToolCallDelta{{
				ID:       "tool_call_1",
				Type:     "function",
				Function: &core.ToolCallFunction{Name: "say_name", Arguments: invalidToolCallArg},
			}},
		},
		{Role: "user", Content: "This is my response"},
	}
}

func TestInvalidToolCallArgsAreIgnored(t *testing.T) {
	transport := &captureTransport{}
	anthropic := llms.NewAnthropic(llm.LLMOptions{Model: "not-important", APIKey: "invalid"})
	anthropic.HTTPClient = &http.Client{Transport: transport}

	if _, err := anthropic.Chat(context.Background(), invalidToolCallMessages(), &core.LLMFullCompletionOptions{}); err != nil {
		t.Fatalf("chat: %v", err)
	}
	if !strings.Contains(transport.body, `"name":"say_name"`) || !strings.Contains(transport.body, `"input":{}`) {
		t.Fatalf("invalid tool call args should be cleared: %s", transport.body)
	}

	// 请求体应是合法 JSON。
	var parsed map[string]any
	if err := json.Unmarshal([]byte(transport.body), &parsed); err != nil {
		t.Fatalf("request body is not JSON: %v", err)
	}
}
