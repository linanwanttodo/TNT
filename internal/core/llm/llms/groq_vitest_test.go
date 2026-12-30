// 文件用途：Groq provider 的 OpenAI 子类测试（provider 名、默认 API base、模型名映射、请求形态）。
// 来源：core/llm/llms/Groq.vitest.ts + core/llm/llms/test-utils/openai-test-utils.ts
package llms

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestGroqProviderContract(t *testing.T) {
	t.Run("provider 名正确", func(t *testing.T) {
		o := NewGroq(core.LLMOptions{Model: "gpt-4"})
		if o.ProviderName() != "groq" {
			t.Fatalf("providerName = %q", o.ProviderName())
		}
	})

	t.Run("默认 API base 正确", func(t *testing.T) {
		o := NewGroq(core.LLMOptions{Model: "gpt-4"})
		if o.APIBase != "https://api.groq.com/openai/v1/" {
			t.Fatalf("apiBase = %q", o.APIBase)
		}
	})

	t.Run("模型名转换", func(t *testing.T) {
		o := NewGroq(core.LLMOptions{Model: "gpt-4"})
		cases := map[string]string{
			"mistral-8x7b": "mixtral-8x7b-32768",
			"llama3-8b":    "llama3-8b-8192",
			"llama3-70b":   "llama3-70b-8192",
			"unknown":      "unknown",
		}
		for input, want := range cases {
			if got := o.ConvertModelName(input); got != want {
				t.Fatalf("convertModelName(%q) = %q, want %q", input, got, want)
			}
		}
	})

	t.Run("streamChat 发送合法请求并流式返回", func(t *testing.T) {
		var got string
		runOpenAISubclassTests(t, NewGroqFromOptions, []openAISubclassTest{{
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

// NewGroqFromOptions 是测试用构造包装。
func NewGroqFromOptions(options core.LLMOptions) *OpenAI {
	return NewGroq(options)
}
