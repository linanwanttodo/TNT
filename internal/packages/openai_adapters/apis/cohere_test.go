// 本文件：cohere.go 的单元测试（原 Cohere.test.ts 1:1 移植）。
package apis

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

const cohereChatResponse = `{
	"id": "resp-1",
	"text": "hello",
	"finish_reason": "COMPLETE",
	"meta": {"tokens": {"input_tokens": 3, "output_tokens": 2}}
}`

func TestCohereKeepsV1Segment(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/v1/rerank":
			_, _ = w.Write([]byte(`{"results":[{"index":0,"relevance_score":0.9}]}`))
		case "/v1/embed":
			_, _ = w.Write([]byte(`{"embeddings":[[0.1,0.2]]}`))
		default:
			_, _ = w.Write([]byte(cohereChatResponse))
		}
	}))
	defer server.Close()

	api := NewCohereApi(LlmConfig{Provider: "cohere", APIKey: "key", APIBase: server.URL})
	if _, err := api.ChatCompletionNonStream(context.Background(), ChatCompletionCreateParams{
		Model:    "command-r",
		Messages: []ChatCompletionMessageParam{{Role: "user", Content: "hi"}},
	}); err != nil {
		t.Fatalf("chat failed: %v", err)
	}
	if _, err := api.Rerank(context.Background(), RerankCreateParams{Model: "rerank-v3", Query: "q", Documents: []string{"a"}}); err != nil {
		t.Fatalf("rerank failed: %v", err)
	}
	if _, err := api.Embed(context.Background(), EmbeddingCreateParams{Model: "embed-v4", Input: []string{"a"}}); err != nil {
		t.Fatalf("embed failed: %v", err)
	}
	want := []string{"/v1/chat", "/v1/rerank", "/v1/embed"}
	if !reflect.DeepEqual(paths, want) {
		t.Errorf("paths = %v, want %v", paths, want)
	}
}

func TestCohereAddsV1ToCustomBase(t *testing.T) {
	for _, suffix := range []string{"", "/", "/v1", "/v1/"} {
		var gotPath string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			_, _ = w.Write([]byte(cohereChatResponse))
		}))
		api := NewCohereApi(LlmConfig{Provider: "cohere", APIKey: "key", APIBase: server.URL + suffix})
		if _, err := api.ChatCompletionNonStream(context.Background(), ChatCompletionCreateParams{
			Model:    "command-r",
			Messages: []ChatCompletionMessageParam{{Role: "user", Content: "hi"}},
		}); err != nil {
			t.Fatalf("chat failed: %v", err)
		}
		if gotPath != "/v1/chat" {
			t.Errorf("suffix %q: path = %q, want /v1/chat", suffix, gotPath)
		}
		server.Close()
	}
}

func TestCohereConvertBodyDoesNotMutateMessages(t *testing.T) {
	var bodies []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		bodies = append(bodies, body)
		_, _ = w.Write([]byte(cohereChatResponse))
	}))
	defer server.Close()

	api := NewCohereApi(LlmConfig{Provider: "cohere", APIKey: "key", APIBase: server.URL})
	messages := []ChatCompletionMessageParam{
		{Role: "system", Content: "be terse"},
		{Role: "user", Content: "first"},
		{Role: "assistant", Content: "reply"},
		{Role: "user", Content: "second"},
	}
	if _, err := api.ChatCompletionNonStream(context.Background(), ChatCompletionCreateParams{Model: "command-r", Messages: messages}); err != nil {
		t.Fatalf("first request failed: %v", err)
	}
	if _, err := api.ChatCompletionNonStream(context.Background(), ChatCompletionCreateParams{Model: "command-r", Messages: messages}); err != nil {
		t.Fatalf("second request failed: %v", err)
	}
	if len(messages) != 4 || messages[3].Content != "second" {
		t.Errorf("messages were mutated: %#v", messages)
	}
	wantHistory := []any{
		map[string]any{"role": "USER", "message": "first"},
		map[string]any{"role": "CHATBOT", "message": "reply"},
	}
	for i, body := range bodies {
		if body["message"] != "second" {
			t.Errorf("call %d: message = %#v", i, body["message"])
		}
		if body["preamble"] != "be terse" {
			t.Errorf("call %d: preamble = %#v", i, body["preamble"])
		}
		if !reflect.DeepEqual(body["chat_history"], wantHistory) {
			t.Errorf("call %d: chat_history = %#v", i, body["chat_history"])
		}
	}
}
