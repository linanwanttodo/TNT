// 本文件：deep_seek.go 的单元测试（原 DeepSeek.test.ts 1:1 移植）。
package apis

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newSSEServer(t *testing.T, path string, body any, onRequest func(r *http.Request, payload map[string]any)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if path != "" && r.URL.Path != path {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(raw, &payload)
		if onRequest != nil {
			onRequest(r, payload)
		}
		w.Header().Set("Content-Type", "application/event-stream")
		encoded, _ := json.Marshal(body)
		_, _ = w.Write([]byte("data: " + string(encoded) + "\n\n"))
	}))
}

func TestDeepSeekFimSendsBetaEndpoint(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	server := newSSEServer(t, "", map[string]any{
		"choices": []any{map[string]any{"text": "def fib(a):"}},
	}, func(r *http.Request, payload map[string]any) {
		gotPath = r.URL.Path
		gotBody = payload
	})
	defer server.Close()

	api := NewDeepSeekApi(LlmConfig{Provider: "deepseek", APIKey: "key", APIBase: server.URL + "/"})
	maxTokens := 128
	temperature := 0.2
	topP := 0.9
	freq := 1.0
	pres := 1.0
	stream := api.FimStream(context.Background(), FimCreateParamsStreaming{
		CompletionCreateParams: CompletionCreateParams{
			Model:            "deepseek-v4-pro",
			Prompt:           "def fib(a):",
			MaxTokens:        &maxTokens,
			Temperature:      &temperature,
			TopP:             &topP,
			FrequencyPenalty: &freq,
			PresencePenalty:  &pres,
			Stop:             []string{"</code>"},
			Stream:           true,
		},
		Suffix: "    return fib(a - 1)",
	})
	if _, err := stream.Collect(); err != nil {
		t.Fatalf("fim stream failed: %v", err)
	}
	if gotPath != "/beta/completions" {
		t.Errorf("path = %q, want /beta/completions", gotPath)
	}
	want := map[string]any{
		"model": "deepseek-v4-pro", "prompt": "def fib(a):", "suffix": "    return fib(a - 1)",
		"max_tokens": float64(128), "temperature": 0.2, "top_p": 0.9,
		"stop": []any{"</code>"}, "stream": true,
	}
	if len(gotBody) != len(want) {
		t.Errorf("body keys = %#v", gotBody)
	}
	for k, v := range want {
		if !jsonEqual(gotBody[k], v) {
			t.Errorf("body[%q] = %#v, want %#v", k, gotBody[k], v)
		}
	}
}

func jsonEqual(a, b any) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

func TestDeepSeekFimOmitsPenalties(t *testing.T) {
	var gotBody map[string]any
	server := newSSEServer(t, "", map[string]any{
		"choices": []any{map[string]any{"text": ""}},
	}, func(_ *http.Request, payload map[string]any) { gotBody = payload })
	defer server.Close()

	api := NewDeepSeekApi(LlmConfig{Provider: "deepseek", APIKey: "key", APIBase: server.URL + "/"})
	freq := 0.5
	pres := 0.5
	if _, err := api.FimStream(context.Background(), FimCreateParamsStreaming{
		CompletionCreateParams: CompletionCreateParams{
			Model: "deepseek-v4-pro", Prompt: "a", FrequencyPenalty: &freq, PresencePenalty: &pres, Stream: true,
		},
		Suffix: "b",
	}).Collect(); err != nil {
		t.Fatalf("fim stream failed: %v", err)
	}
	if _, ok := gotBody["frequency_penalty"]; ok {
		t.Errorf("frequency_penalty should be omitted")
	}
	if _, ok := gotBody["presence_penalty"]; ok {
		t.Errorf("presence_penalty should be omitted")
	}
}

func TestDeepSeekFimUsesConfiguredEndpoint(t *testing.T) {
	var gotPath string
	server := newSSEServer(t, "", map[string]any{
		"choices": []any{map[string]any{"text": ""}},
	}, func(r *http.Request, _ map[string]any) { gotPath = r.URL.Path })
	defer server.Close()

	api := NewDeepSeekApi(LlmConfig{Provider: "deepseek", APIKey: "key", APIBase: server.URL + "/deepseek/"})
	if _, err := api.FimStream(context.Background(), FimCreateParamsStreaming{
		CompletionCreateParams: CompletionCreateParams{Model: "deepseek-v4-pro", Prompt: "a", Stream: true},
		Suffix:                 "b",
	}).Collect(); err != nil {
		t.Fatalf("fim stream failed: %v", err)
	}
	if gotPath != "/deepseek/beta/completions" {
		t.Errorf("path = %q", gotPath)
	}
}
