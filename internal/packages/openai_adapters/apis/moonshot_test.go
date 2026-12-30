// 本文件：moonshot.go 的单元测试（原 Moonshot.test.ts 1:1 移植）。
package apis

import (
	"context"
	"net/http"
	"testing"
)

func TestMoonshotFimUsesChatWithFillMarker(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	server := newSSEServer(t, "", map[string]any{
		"choices": []any{map[string]any{"delta": map[string]any{"content": "fib(a - 1)"}}},
	}, func(r *http.Request, payload map[string]any) {
		gotPath = r.URL.Path
		gotBody = payload
	})
	defer server.Close()

	api := NewMoonshotApi(LlmConfig{Provider: "moonshot", APIKey: "key", APIBase: server.URL + "/v1/"})
	maxTokens := 128
	temperature := 0.2
	topP := 0.9
	if _, err := api.FimStream(context.Background(), FimCreateParamsStreaming{
		CompletionCreateParams: CompletionCreateParams{
			Model:       "kimi-k3",
			Prompt:      "def fib(a):",
			MaxTokens:   &maxTokens,
			Temperature: &temperature,
			TopP:        &topP,
			Stop:        []string{"</code>"},
			Stream:      true,
		},
		Suffix: "    return fib(a - 1)",
	}).Collect(); err != nil {
		t.Fatalf("fim failed: %v", err)
	}
	if gotPath != "/v1/chat/completions" {
		t.Errorf("path = %q", gotPath)
	}
	if gotBody["model"] != "kimi-k3" || gotBody["max_tokens"].(float64) != 128 {
		t.Errorf("body = %#v", gotBody)
	}
	messages, _ := gotBody["messages"].([]any)
	if len(messages) != 1 {
		t.Fatalf("messages = %#v", messages)
	}
	msg, _ := messages[0].(map[string]any)
	if msg["role"] != "user" || msg["content"] != "def fib(a):[fill]    return fib(a - 1)" {
		t.Errorf("message = %#v", msg)
	}
}

func TestMoonshotKeepsConfiguredAPIBase(t *testing.T) {
	var gotPath string
	server := newSSEServer(t, "", map[string]any{
		"choices": []any{map[string]any{"delta": map[string]any{"content": ""}}},
	}, func(r *http.Request, _ map[string]any) { gotPath = r.URL.Path })
	defer server.Close()

	api := NewMoonshotApi(LlmConfig{Provider: "moonshot", APIKey: "key", APIBase: server.URL + "/v1/"})
	if _, err := api.FimStream(context.Background(), FimCreateParamsStreaming{
		CompletionCreateParams: CompletionCreateParams{Model: "kimi-k3", Prompt: "a", Stream: true},
		Suffix:                 "b",
	}).Collect(); err != nil {
		t.Fatalf("fim failed: %v", err)
	}
	if gotPath != "/v1/chat/completions" {
		t.Errorf("path = %q", gotPath)
	}
}

func TestSupportsCacheOptions(t *testing.T) {
	cases := map[string]bool{
		"kimi-k3":        true,
		"kimi-k2":        false,
		"kimi-latest":    true,
		"moonshot-v1-8k": true,
		"other-model":    false,
	}
	for model, want := range cases {
		if got := supportsCacheOptions(model); got != want {
			t.Errorf("supportsCacheOptions(%q) = %v, want %v", model, got, want)
		}
	}
}
