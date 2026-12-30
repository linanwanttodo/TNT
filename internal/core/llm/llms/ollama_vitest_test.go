// 文件用途：Ollama provider 行为测试（用量透传、消息转换、tool→system 重排）。
// 来源：core/llm/llms/Ollama.vitest.ts
package llms

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func newTestOllama() *Ollama {
	b := newProviderBase("ollama", core.LLMOptions{}, core.LLMOptions{Model: "test-model"})
	return &Ollama{providerBase: b, installingModel: map[string]bool{}}
}

func TestOllamaStreamChatUsage(t *testing.T) {
	lines := []map[string]any{
		{
			"model":      "test-model",
			"created_at": "now",
			"done":       false,
			"message":    map[string]any{"role": "assistant", "content": "hi"},
		},
		{
			"model":                "test-model",
			"created_at":           "now",
			"done":                 true,
			"done_reason":          "stop",
			"message":              map[string]any{"role": "assistant", "content": ""},
			"prompt_eval_count":    21,
			"eval_count":           7,
			"total_duration":       0,
			"load_duration":        0,
			"prompt_eval_duration": 0,
			"eval_duration":        0,
			"context":              []any{},
		},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/show":
			w.WriteHeader(http.StatusNotFound)
		case "/api/chat":
			for _, line := range lines {
				payload, _ := json.Marshal(line)
				w.Write(payload)
				w.Write([]byte("\n"))
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	ollama := NewOllama(core.LLMOptions{
		Model:   "test-model",
		APIBase: server.URL + "/",
	})
	ollama.HTTPClient = server.Client()

	var messages []core.ChatMessage
	_, err := ollama.StreamChat(context.Background(),
		[]core.ChatMessage{{Role: "user", Content: "hello"}},
		&core.LLMFullCompletionOptions{},
		nil,
		func(msg core.ChatMessage) error {
			messages = append(messages, msg)
			return nil
		})
	if err != nil {
		t.Fatalf("stream chat failed: %v", err)
	}
	var metered *core.ChatMessage
	for i := range messages {
		if messages[i].Usage != nil {
			metered = &messages[i]
		}
	}
	if metered == nil {
		t.Fatal("expected a message carrying usage")
	}
	if metered.Role != "assistant" {
		t.Errorf("role = %s, want assistant", metered.Role)
	}
	if metered.Usage.CompletionTokens != 7 || metered.Usage.PromptTokens != 21 {
		t.Errorf("usage = %+v, want completion 7 prompt 21", *metered.Usage)
	}
}

func TestOllamaConvertToOllamaMessage(t *testing.T) {
	ollama := newTestOllama()

	t.Run("converts a basic user message", func(t *testing.T) {
		result := ollama.convertToOllamaMessage(core.ChatMessage{Role: "user", Content: "hello"})
		if result.Role != "user" || result.Content != "hello" {
			t.Errorf("got %+v", result)
		}
	})

	t.Run("converts assistant message with toolCalls, stripping index and other unsupported fields", func(t *testing.T) {
		msg := core.ChatMessage{
			Role:    "assistant",
			Content: "",
			ToolCalls: []core.ToolCallDelta{{
				ID:   "tc_123",
				Type: "function",
				Function: &core.ToolCallFunction{
					Name:      "get_weather",
					Arguments: `{"city":"London"}`,
				},
			}},
		}
		result := ollama.convertToOllamaMessage(msg)
		if len(result.ToolCalls) != 1 {
			t.Fatalf("tool_calls length = %d, want 1", len(result.ToolCalls))
		}
		want := ollamaToolCall{Function: ollamaToolCallFunction{
			Name:      "get_weather",
			Arguments: map[string]any{"city": "London"},
		}}
		if !reflect.DeepEqual(result.ToolCalls[0], want) {
			t.Errorf("tool_calls[0] = %+v, want %+v", result.ToolCalls[0], want)
		}
	})

	t.Run("handles toolCalls with object arguments (not string)", func(t *testing.T) {
		msg := core.ChatMessage{
			Role:    "assistant",
			Content: "",
			ToolCalls: []core.ToolCallDelta{{
				ID:   "tc_456",
				Type: "function",
				Function: &core.ToolCallFunction{
					Name:      "search",
					Arguments: `{"query":"test"}`,
				},
			}},
		}
		result := ollama.convertToOllamaMessage(msg)
		if !reflect.DeepEqual(result.ToolCalls[0].Function.Arguments, map[string]any{"query": "test"}) {
			t.Errorf("arguments = %v", result.ToolCalls[0].Function.Arguments)
		}
	})

	t.Run("does not add tool_calls for assistant messages without them", func(t *testing.T) {
		result := ollama.convertToOllamaMessage(core.ChatMessage{Role: "assistant", Content: "Sure!"})
		if result.ToolCalls != nil {
			t.Errorf("expected nil tool_calls, got %v", result.ToolCalls)
		}
	})

	t.Run("converts tool result messages", func(t *testing.T) {
		result := ollama.convertToOllamaMessage(core.ChatMessage{Role: "tool", Content: `{"temp": 20}`, ToolCallID: "tc_123"})
		if result.Role != "tool" || result.Content != `{"temp": 20}` {
			t.Errorf("got %+v", result)
		}
	})

	t.Run("filters out toolCalls without a function name", func(t *testing.T) {
		msg := core.ChatMessage{
			Role:    "assistant",
			Content: "",
			ToolCalls: []core.ToolCallDelta{
				{ID: "tc_1", Type: "function", Function: &core.ToolCallFunction{Name: "valid_tool", Arguments: "{}"}},
				{ID: "tc_2", Type: "function", Function: &core.ToolCallFunction{Name: "", Arguments: "{}"}},
			},
		}
		result := ollama.convertToOllamaMessage(msg)
		if len(result.ToolCalls) != 1 || result.ToolCalls[0].Function.Name != "valid_tool" {
			t.Errorf("tool_calls = %+v", result.ToolCalls)
		}
	})
}

func TestOllamaReorderMessagesForToolCompat(t *testing.T) {
	ollama := newTestOllama()

	t.Run("moves system message from after tool to before assistant+tool block", func(t *testing.T) {
		messages := []ollamaChatMessage{
			{Role: "system", Content: "You are helpful"},
			{Role: "user", Content: "What's the weather?"},
			{Role: "assistant", Content: "", ToolCalls: []ollamaToolCall{{Function: ollamaToolCallFunction{Name: "get_weather", Arguments: map[string]any{}}}}},
			{Role: "tool", Content: `{"temp": 20}`},
			{Role: "system", Content: "Use metric units"},
			{Role: "user", Content: "Thanks"},
		}
		result := ollama.reorderMessagesForToolCompat(messages)
		for i := 1; i < len(result); i++ {
			if result[i].Role == "system" && result[i-1].Role == "tool" {
				t.Errorf("system message still follows tool at %d", i)
			}
		}
		sysIdx, assistantIdx := -1, -1
		for i, m := range result {
			if m.Role == "system" && m.Content == "Use metric units" {
				sysIdx = i
			}
			if m.Role == "assistant" && assistantIdx == -1 {
				assistantIdx = i
			}
		}
		if sysIdx >= assistantIdx {
			t.Errorf("system index %d should be before assistant index %d", sysIdx, assistantIdx)
		}
	})

	t.Run("does not modify messages when no system follows tool", func(t *testing.T) {
		messages := []ollamaChatMessage{
			{Role: "system", Content: "You are helpful"},
			{Role: "user", Content: "Hello"},
			{Role: "assistant", Content: "Hi there"},
		}
		result := ollama.reorderMessagesForToolCompat(messages)
		if !reflect.DeepEqual(result, messages) {
			t.Errorf("messages changed: %+v", result)
		}
	})

	t.Run("handles multiple tool results before a system message", func(t *testing.T) {
		messages := []ollamaChatMessage{
			{Role: "user", Content: "Do two things"},
			{Role: "assistant", Content: "", ToolCalls: []ollamaToolCall{
				{Function: ollamaToolCallFunction{Name: "tool1", Arguments: map[string]any{}}},
				{Function: ollamaToolCallFunction{Name: "tool2", Arguments: map[string]any{}}},
			}},
			{Role: "tool", Content: "result1"},
			{Role: "tool", Content: "result2"},
			{Role: "system", Content: "extra instructions"},
		}
		result := ollama.reorderMessagesForToolCompat(messages)
		sysIdx, assistantIdx := -1, -1
		for i, m := range result {
			if m.Content == "extra instructions" {
				sysIdx = i
			}
			if m.Role == "assistant" && assistantIdx == -1 {
				assistantIdx = i
			}
		}
		if sysIdx >= assistantIdx {
			t.Errorf("system index %d should be before assistant index %d", sysIdx, assistantIdx)
		}
		for i := 1; i < len(result); i++ {
			if result[i].Role == "system" && result[i-1].Role == "tool" {
				t.Errorf("system message still follows tool at %d", i)
			}
		}
	})

	t.Run("handles system message after tool when no preceding assistant", func(t *testing.T) {
		messages := []ollamaChatMessage{
			{Role: "tool", Content: "result"},
			{Role: "system", Content: "instructions"},
		}
		result := ollama.reorderMessagesForToolCompat(messages)
		if result[0].Role != "system" || result[1].Role != "tool" {
			t.Errorf("unexpected order: %+v", result)
		}
	})
}
