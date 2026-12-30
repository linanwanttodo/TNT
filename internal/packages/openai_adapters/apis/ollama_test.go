// 本文件：ollama.go 的单元测试（原 Ollama.test.ts 1:1 移植）。
package apis

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOllamaShowURL(t *testing.T) {
	cases := map[string]string{
		"http://localhost:11434/v1":  "http://localhost:11434/api/show",
		"http://localhost:11434/v1/": "http://localhost:11434/api/show",
		"":                           "http://localhost:11434/api/show",
	}
	for input, want := range cases {
		if got := OllamaShowURL(input); got != want {
			t.Errorf("OllamaShowURL(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestExtractOllamaContextLength(t *testing.T) {
	cases := []struct {
		name string
		show any
		want int
	}{
		{"num_ctx in model_info", map[string]any{"model_info": map[string]any{"num_ctx": float64(16384)}}, 16384},
		{"architecture context_length", map[string]any{"model_info": map[string]any{"llama.context_length": float64(131072)}}, 131072},
		{"parameters override", map[string]any{"model_info": map[string]any{}, "parameters": "stop <|im_end|>\nnum_ctx 4096"}, 4096},
		{"no window", map[string]any{"model_info": map[string]any{}}, 0},
		{"nil", nil, 0},
		{"string", "nope", 0},
	}
	for _, tc := range cases {
		if got := ExtractOllamaContextLength(tc.show); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestFetchOllamaContextLength(t *testing.T) {
	var methods []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method+","+r.URL.Path)
		if r.URL.Path != "/api/show" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"model_info":{"num_ctx":16384}}`))
	}))
	defer server.Close()

	if got := FetchOllamaContextLength(server.URL+"/v1", "qwen3"); got != 16384 {
		t.Errorf("got %d, want 16384", got)
	}
	if len(methods) != 1 || methods[0] != "POST,/api/show" {
		t.Errorf("requests = %v", methods)
	}
}

func TestFetchOllamaContextLengthNotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("model not found"))
	}))
	defer server.Close()
	if got := FetchOllamaContextLength(server.URL+"/v1", "nope"); got != 0 {
		t.Errorf("got %d, want 0", got)
	}
}

func TestFetchOllamaContextLengthUnreachable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := server.URL + "/v1"
	server.Close()
	if got := FetchOllamaContextLength(url, "qwen3"); got != 0 {
		t.Errorf("got %d, want 0", got)
	}
}

func TestDefaultOllamaContextLength(t *testing.T) {
	if DefaultOllamaContextLength != 8192 {
		t.Errorf("DefaultOllamaContextLength = %d, want 8192", DefaultOllamaContextLength)
	}
}

func TestOllamaDiscoverContextLength(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"model_info":{"num_ctx":16384}}`))
	}))
	defer server.Close()
	api := NewOllamaApi(LlmConfig{Provider: "ollama", APIBase: server.URL + "/v1", Model: "qwen3"})
	if got := api.DiscoverContextLength(); got != 16384 {
		t.Errorf("got %d, want 16384", got)
	}
}

func TestOllamaDiscoverContextLengthFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := server.URL + "/v1"
	server.Close()
	api := NewOllamaApi(LlmConfig{Provider: "ollama", APIBase: url, Model: "qwen3"})
	if got := api.DiscoverContextLength(); got != 0 {
		t.Errorf("got %d, want 0", got)
	}
}
