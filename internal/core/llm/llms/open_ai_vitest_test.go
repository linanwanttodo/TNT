// 文件用途：OpenAI provider 请求构造测试（流式对话、补全、o 系列、工具、嵌入）。
// 来源：core/llm/llms/OpenAI.vitest.ts
package llms

import (
	"context"
	"net/http"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestOpenAIRequests(t *testing.T) {
	t.Run("streamChat sends a valid request", func(t *testing.T) {
		llm := NewOpenAI(core.LLMOptions{APIKey: openAITestAPIKey, Model: "gpt-4", APIBase: "https://api.openai.com/v1/"})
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
	})

	t.Run("chat sends a valid request", func(t *testing.T) {
		llm := NewOpenAI(core.LLMOptions{APIKey: openAITestAPIKey, Model: "gpt-4", APIBase: "https://api.openai.com/v1/"})
		runOpenAIRequestTest(t, llm, "chat", openAIHelloWorldStream(), nil,
			func(ctx context.Context, llm *OpenAI) error {
				_, err := llm.Chat(ctx, []core.ChatMessage{{Role: "user", Content: "hello"}}, &core.LLMFullCompletionOptions{})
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
	})

	t.Run("streamComplete sends a valid request", func(t *testing.T) {
		llm := NewOpenAI(core.LLMOptions{APIKey: openAITestAPIKey, Model: "gpt-4", APIBase: "https://api.openai.com/v1/"})
		runOpenAIRequestTest(t, llm, "streamComplete", openAIHelloWorldStream(), nil,
			func(ctx context.Context, llm *OpenAI) error {
				_, err := llm.StreamComplete(ctx, "Hello", &core.LLMFullCompletionOptions{}, func(string) error { return nil })
				return err
			},
			openAIExpectedRequest{
				URL:     "https://api.openai.com/v1/chat/completions",
				Method:  http.MethodPost,
				Headers: openAIExpectedHeaders(),
				Body: `{
					"model": "gpt-4",
					"messages": [{"role": "user", "content": "Hello"}],
					"stream": true,
					"max_tokens": 2048
				}`,
			})
	})

	t.Run("complete sends a valid request", func(t *testing.T) {
		llm := NewOpenAI(core.LLMOptions{APIKey: openAITestAPIKey, Model: "gpt-4", APIBase: "https://api.openai.com/v1/"})
		runOpenAIRequestTest(t, llm, "complete", openAIHelloWorldStream(), nil,
			func(ctx context.Context, llm *OpenAI) error {
				_, err := llm.Complete(ctx, "Hello", &core.LLMFullCompletionOptions{})
				return err
			},
			openAIExpectedRequest{
				URL:     "https://api.openai.com/v1/chat/completions",
				Method:  http.MethodPost,
				Headers: openAIExpectedHeaders(),
				Body: `{
					"model": "gpt-4",
					"messages": [{"role": "user", "content": "Hello"}],
					"stream": true,
					"max_tokens": 2048
				}`,
			})
	})

	t.Run("handles O1 models correctly", func(t *testing.T) {
		llm := NewOpenAI(core.LLMOptions{APIKey: openAITestAPIKey, Model: "o3-mini", APIBase: "https://api.openai.com/v1/"})
		runOpenAIRequestTest(t, llm, "chat",
			[]any{map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": "Hello world"}}}}},
			nil,
			func(ctx context.Context, llm *OpenAI) error {
				opts := &core.LLMFullCompletionOptions{}
				opts.MaxTokens = ptr(100)
				_, err := llm.Chat(ctx, []core.ChatMessage{{Role: "user", Content: "hello"}}, opts)
				return err
			},
			openAIExpectedRequest{
				URL:     "https://api.openai.com/v1/chat/completions",
				Method:  http.MethodPost,
				Headers: openAIExpectedHeaders(),
				Body: `{
					"model": "o3-mini",
					"messages": [{"role": "user", "content": "hello"}],
					"stream": true,
					"max_completion_tokens": 100
				}`,
			})
	})

	t.Run("handles tools", func(t *testing.T) {
		llm := NewOpenAI(core.LLMOptions{APIKey: openAITestAPIKey, Model: "gpt-4", APIBase: "https://api.openai.com/v1/"})
		tools := []core.Tool{{
			Type: "function",
			Function: core.ToolFunction{
				Name:        "test_function",
				Description: "Test function",
				Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
			},
		}}
		runOpenAIRequestTest(t, llm, "chat",
			[]any{map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": "I'll help you"}}}}},
			nil,
			func(ctx context.Context, llm *OpenAI) error {
				opts := &core.LLMFullCompletionOptions{}
				opts.Tools = tools
				_, err := llm.Chat(ctx, []core.ChatMessage{{Role: "user", Content: "hello"}}, opts)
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
					"max_tokens": 2048,
					"tools": [{
						"type": "function",
						"function": {
							"name": "test_function",
							"description": "Test function",
							"parameters": {"type": "object", "properties": {}}
						}
					}]
				}`,
			})
	})

	t.Run("handles custom max tokens", func(t *testing.T) {
		llm := NewOpenAI(core.LLMOptions{APIKey: openAITestAPIKey, Model: "gpt-4", APIBase: "https://api.openai.com/v1/"})
		runOpenAIRequestTest(t, llm, "chat",
			[]any{map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": "Hello"}}}}},
			nil,
			func(ctx context.Context, llm *OpenAI) error {
				opts := &core.LLMFullCompletionOptions{}
				opts.MaxTokens = ptr(500)
				_, err := llm.Chat(ctx, []core.ChatMessage{{Role: "user", Content: "hello"}}, opts)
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
					"max_tokens": 500
				}`,
			})
	})

	t.Run("handles embeddings", func(t *testing.T) {
		llm := NewOpenAI(core.LLMOptions{APIKey: openAITestAPIKey, Model: "text-embedding-ada-002", APIBase: "https://api.openai.com/v1/"})
		runOpenAIRequestTest(t, llm, "embed", nil,
			map[string]any{"data": []any{
				map[string]any{"embedding": []any{0.1, 0.2, 0.3}},
				map[string]any{"embedding": []any{0.4, 0.5, 0.6}},
			}},
			func(ctx context.Context, llm *OpenAI) error {
				_, err := llm.Embed(ctx, []string{"Hello", "World"})
				return err
			},
			openAIExpectedRequest{
				URL:     "https://api.openai.com/v1/embeddings",
				Method:  http.MethodPost,
				Headers: openAIExpectedHeaders(),
				Body: `{
					"input": ["Hello", "World"],
					"model": "text-embedding-ada-002"
				}`,
			})
	})
}
