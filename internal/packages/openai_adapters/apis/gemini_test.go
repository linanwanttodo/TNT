// 本文件：gemini.go 的单元测试（原 Gemini.test.ts 1:1 移植）。
package apis

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestSplitGeminiAPIBase(t *testing.T) {
	cases := []struct {
		input      string
		wantBase   string
		wantVerion string
	}{
		{"https://generativelanguage.googleapis.com/v1beta/", "https://generativelanguage.googleapis.com", "v1beta"},
		{"http://127.0.0.1:3425/v1beta/", "http://127.0.0.1:3425", "v1beta"},
		{"https://gw.example.com/proxy/v1beta/", "https://gw.example.com/proxy", "v1beta"},
		{"https://generativelanguage.googleapis.com/v1/", "https://generativelanguage.googleapis.com", "v1"},
		{"http://localhost:11434/", "http://localhost:11434", ""},
	}
	for _, tc := range cases {
		base, version := SplitGeminiAPIBase(tc.input)
		if base != tc.wantBase || version != tc.wantVerion {
			t.Errorf("SplitGeminiAPIBase(%q) = (%q,%q), want (%q,%q)", tc.input, base, version, tc.wantBase, tc.wantVerion)
		}
	}
}

func newGeminiTestApi() *GeminiApi {
	return NewGeminiApi(LlmConfig{Provider: "gemini", APIKey: "test-key"})
}

func contentsOf(t *testing.T, body map[string]any) []map[string]any {
	t.Helper()
	items, ok := body["contents"].([]map[string]any)
	if ok {
		return items
	}
	raw, ok := body["contents"].([]any)
	if !ok {
		t.Fatalf("contents is %#v", body["contents"])
	}
	out := make([]map[string]any, len(raw))
	for i, item := range raw {
		out[i] = item.(map[string]any)
	}
	return out
}

func TestGeminiMergesConsecutiveToolResponses(t *testing.T) {
	api := newGeminiTestApi()
	body := api.ConvertBody(ChatCompletionCreateParams{
		Model: "gemini-2.5-flash",
		Messages: []ChatCompletionMessageParam{
			{Role: "user", Content: "Use the tools"},
			{Role: "assistant", ToolCalls: []ChatCompletionMessageToolCall{
				{ID: "call_1", Type: "function", Function: ToolCallFunction{Name: "tool_a", Arguments: "{}"}},
				{ID: "call_2", Type: "function", Function: ToolCallFunction{Name: "tool_b", Arguments: "{}"}},
			}},
			{Role: "tool", Content: "result_a", ToolCallID: "call_1"},
			{Role: "tool", Content: "result_b", ToolCallID: "call_2"},
		},
	}, true)
	contents := contentsOf(t, body)
	if len(contents) != 3 {
		t.Fatalf("contents = %d, want 3: %#v", len(contents), contents)
	}
	if contents[0]["role"] != "user" || contents[1]["role"] != "model" || contents[2]["role"] != "user" {
		t.Errorf("roles = %v/%v/%v", contents[0]["role"], contents[1]["role"], contents[2]["role"])
	}
	parts := contents[2]["parts"].([]any)
	if len(parts) != 2 {
		t.Fatalf("parts = %#v", parts)
	}
	for _, part := range parts {
		if _, ok := part.(map[string]any)["functionResponse"]; !ok {
			t.Errorf("expected functionResponse: %#v", part)
		}
	}
}

func TestGeminiMergesToolResponseWithUserMessage(t *testing.T) {
	api := newGeminiTestApi()
	body := api.ConvertBody(ChatCompletionCreateParams{
		Model: "gemini-2.5-flash",
		Messages: []ChatCompletionMessageParam{
			{Role: "user", Content: "Use the tool"},
			{Role: "assistant", ToolCalls: []ChatCompletionMessageToolCall{
				{ID: "call_1", Type: "function", Function: ToolCallFunction{Name: "tool_a", Arguments: "{}"}},
			}},
			{Role: "tool", Content: "result_a", ToolCallID: "call_1"},
			{Role: "user", Content: "Now do something else"},
		},
	}, true)
	contents := contentsOf(t, body)
	if len(contents) != 3 {
		t.Fatalf("contents = %d, want 3", len(contents))
	}
	if contents[2]["role"] != "user" || len(contents[2]["parts"].([]any)) != 2 {
		t.Errorf("merged turn = %#v", contents[2])
	}
}

func TestGeminiMergesConsecutiveModelMessages(t *testing.T) {
	api := newGeminiTestApi()
	body := api.ConvertBody(ChatCompletionCreateParams{
		Model: "gemini-2.5-flash",
		Messages: []ChatCompletionMessageParam{
			{Role: "user", Content: "Hello"},
			{Role: "assistant", Content: "First response"},
			{Role: "assistant", Content: "Second response"},
		},
	}, true)
	contents := contentsOf(t, body)
	if len(contents) != 2 || contents[1]["role"] != "model" || len(contents[1]["parts"].([]any)) != 2 {
		t.Errorf("contents = %#v", contents)
	}
}

func TestGeminiPreservesAlternatingMessages(t *testing.T) {
	api := newGeminiTestApi()
	body := api.ConvertBody(ChatCompletionCreateParams{
		Model: "gemini-2.5-flash",
		Messages: []ChatCompletionMessageParam{
			{Role: "user", Content: "Hello"},
			{Role: "assistant", Content: "Hi there"},
			{Role: "user", Content: "How are you?"},
		},
	}, true)
	contents := contentsOf(t, body)
	if len(contents) != 3 {
		t.Fatalf("contents = %d", len(contents))
	}
	wantRoles := []string{"user", "model", "user"}
	for i, role := range wantRoles {
		if contents[i]["role"] != role {
			t.Errorf("contents[%d].role = %v, want %v", i, contents[i]["role"], role)
		}
	}
}

func TestGeminiThinkingConfig(t *testing.T) {
	if got := GeminiThinkingConfig("gemini-3-flash-preview", "high"); !reflect.DeepEqual(got, map[string]any{"thinkingLevel": "HIGH", "includeThoughts": true}) {
		t.Errorf("3.x thinking = %#v", got)
	}
	if got := GeminiThinkingConfig("gemini-2.5-flash", "high"); !reflect.DeepEqual(got, map[string]any{"thinkingBudget": 16384, "includeThoughts": true}) {
		t.Errorf("2.5 thinking = %#v", got)
	}
	if got := GeminiThinkingConfig("gemini-2.5-flash", ""); got != nil {
		t.Errorf("unset effort = %#v, want nil", got)
	}
}

func TestGeminiConvertBodyCompleteness(t *testing.T) {
	api := newGeminiTestApi()
	result := api.ConvertBody(ChatCompletionCreateParams{
		Model: "gemini-2.5-flash",
		Messages: []ChatCompletionMessageParam{
			{Role: "system", Content: "first"},
			{Role: "developer", Content: "second"},
			{Role: "user", Content: "hi"},
		},
		Tools: []ChatCompletionTool{{
			Type: "function",
			Function: ChatCompletionFunction{
				Name: "lookup",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"q": map[string]any{"anyOf": []any{map[string]any{"type": "string"}, map[string]any{"type": "null"}}},
						"n": map[string]any{"type": []any{"integer", "null"}},
					},
				},
			},
		}},
		ToolChoice:          map[string]any{"type": "function", "function": map[string]any{"name": "lookup"}},
		MaxCompletionTokens: intPtr(123),
		PresencePenalty:     floatPtr(0.5),
		ReasoningEffort:     strPtr("low"),
		Extra: map[string]any{
			"response_format": map[string]any{
				"type":        "json_schema",
				"json_schema": map[string]any{"name": "out", "schema": map[string]any{"type": "object"}},
			},
			"seed": 7.0,
		},
	}, true)

	sys := result["systemInstruction"].(map[string]any)["parts"].([]any)[0].(map[string]any)
	if sys["text"] != "first\n\nsecond" {
		t.Errorf("system text = %#v", sys["text"])
	}
	cfg := result["toolConfig"].(map[string]any)["functionCallingConfig"]
	if !reflect.DeepEqual(cfg, map[string]any{"mode": "ANY", "allowedFunctionNames": []string{"lookup"}}) {
		t.Errorf("toolConfig = %#v", cfg)
	}
	gen := result["generationConfig"].(map[string]any)
	if gen["responseMimeType"] != "application/json" {
		t.Errorf("responseMimeType = %#v", gen["responseMimeType"])
	}
	if !reflect.DeepEqual(gen["responseJsonSchema"], map[string]any{"type": "object"}) {
		t.Errorf("responseJsonSchema = %#v", gen["responseJsonSchema"])
	}
	if gen["maxOutputTokens"] != 123 {
		t.Errorf("maxOutputTokens = %#v", gen["maxOutputTokens"])
	}
	if gen["presencePenalty"] != 0.5 {
		t.Errorf("presencePenalty = %#v", gen["presencePenalty"])
	}
	if gen["seed"] != 7.0 {
		t.Errorf("seed = %#v", gen["seed"])
	}
	thinking := gen["thinkingConfig"].(map[string]any)
	if thinking["thinkingBudget"] != 2048 {
		t.Errorf("thinkingBudget = %#v", thinking["thinkingBudget"])
	}
	decl := result["tools"].([]any)[0].(map[string]any)["functionDeclarations"].([]any)[0].(map[string]any)
	props := decl["parameters"].(map[string]any)["properties"].(map[string]any)
	q := props["q"].(map[string]any)
	if q["type"] != "STRING" || q["nullable"] != true {
		t.Errorf("props.q = %#v", q)
	}
	n := props["n"].(map[string]any)
	if n["type"] != "INTEGER" || n["nullable"] != true {
		t.Errorf("props.n = %#v", n)
	}
}

func TestGeminiKeepsAttachmentMimeTypesAndAssistantText(t *testing.T) {
	api := newGeminiTestApi()
	result := api.ConvertBody(ChatCompletionCreateParams{
		Model: "gemini-2.5-flash",
		Messages: []ChatCompletionMessageParam{
			{Role: "user", Content: []any{
				map[string]any{"type": "text", "text": "look"},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64,AAAA"}},
				map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": "BBBB", "format": "mp3"}},
			}},
			{Role: "assistant", Content: "calling", ToolCalls: []ChatCompletionMessageToolCall{
				{ID: "c1", Type: "function", Function: ToolCallFunction{Name: "lookup", Arguments: "{}"}},
			}},
		},
	}, true)
	contents := contentsOf(t, result)
	userParts := contents[0]["parts"].([]any)
	if userParts[1].(map[string]any)["inlineData"].(map[string]any)["mimeType"] != "image/png" {
		t.Errorf("image mime = %#v", userParts[1])
	}
	if userParts[2].(map[string]any)["inlineData"].(map[string]any)["mimeType"] != "audio/mpeg" {
		t.Errorf("audio mime = %#v", userParts[2])
	}
	modelParts := contents[1]["parts"].([]any)
	if !reflect.DeepEqual(modelParts[0], map[string]any{"text": "calling"}) {
		t.Errorf("assistant text = %#v", modelParts[0])
	}
	if _, ok := modelParts[1].(map[string]any)["functionCall"]; !ok {
		t.Errorf("expected functionCall part: %#v", modelParts[1])
	}
}

func TestGeminiMockNativeEndpoint(t *testing.T) {
	var lastURL string
	var lastBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastURL = r.URL.Path
		if r.URL.RawQuery != "" {
			lastURL += "?" + r.URL.RawQuery
		}
		raw, _ := io.ReadAll(r.Body)
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &lastBody)
		}
		switch {
		case strings.Contains(lastURL, ":streamGenerateContent"):
			w.Header().Set("Content-Type", "text/event-stream")
			chunks := []map[string]any{
				{"candidates": []any{map[string]any{"content": map[string]any{"role": "model", "parts": []any{
					map[string]any{"text": "thinking aloud", "thought": true},
				}}}}},
				{
					"candidates": []any{map[string]any{
						"content": map[string]any{"role": "model", "parts": []any{
							map[string]any{"functionCall": map[string]any{"name": "a", "args": map[string]any{"x": 1}}},
							map[string]any{"functionCall": map[string]any{"name": "b", "args": map[string]any{"y": 2}}},
						}},
						"finishReason": "STOP",
					}},
					"usageMetadata": map[string]any{
						"promptTokenCount": 100, "cachedContentTokenCount": 40,
						"candidatesTokenCount": 10, "thoughtsTokenCount": 5, "totalTokenCount": 115,
					},
				},
			}
			for _, chunk := range chunks {
				encoded, _ := json.Marshal(chunk)
				fmt.Fprintf(w, "data: %s\r\n\r\n", encoded)
			}
		case strings.Contains(lastURL, ":batchEmbedContents"):
			_, _ = w.Write([]byte(`{"embeddings":[{"values":[0.1,0.2]}]}`))
		case strings.HasSuffix(lastURL, "/models"):
			_, _ = w.Write([]byte(`{"models":[{"name":"models/gemini-2.5-flash"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	base := server.URL + "/v1beta/"
	api := NewGeminiApi(LlmConfig{Provider: "gemini", APIKey: "test-key", APIBase: base})
	reasoningEffort := "medium"
	chunks, err := api.ChatCompletionStream(context.Background(), ChatCompletionCreateParams{
		Model:           "gemini-2.5-flash",
		Messages:        []ChatCompletionMessageParam{{Role: "user", Content: "hi"}},
		ReasoningEffort: &reasoningEffort,
		Stream:          true,
	}).Collect()
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if !strings.Contains(lastURL, "/v1beta/models/gemini-2.5-flash:streamGenerateContent") {
		t.Errorf("url = %q", lastURL)
	}
	thinking := lastBody["generationConfig"].(map[string]any)["thinkingConfig"].(map[string]any)
	if thinking["thinkingBudget"].(float64) != 8192 {
		t.Errorf("thinkingConfig = %#v", thinking)
	}
	var reasoning []string
	var calls []ChatCompletionMessageToolCall
	var finishes []string
	var usage *CompletionUsage
	for _, chunk := range chunks {
		if len(chunk.Choices) > 0 {
			choice := chunk.Choices[0]
			if choice.Delta.ReasoningContent != nil {
				reasoning = append(reasoning, *choice.Delta.ReasoningContent)
			}
			calls = append(calls, choice.Delta.ToolCalls...)
			if choice.FinishReason != nil {
				finishes = append(finishes, *choice.FinishReason)
			}
		}
		if chunk.Usage != nil {
			usage = chunk.Usage
		}
	}
	if !reflect.DeepEqual(reasoning, []string{"thinking aloud"}) {
		t.Errorf("reasoning = %v", reasoning)
	}
	if len(calls) != 2 || *calls[0].Index != 0 || *calls[1].Index != 1 || calls[0].Function.Name != "a" || calls[1].Function.Name != "b" {
		t.Errorf("calls = %#v", calls)
	}
	if !containsString(finishes, "tool_calls") {
		t.Errorf("finishes = %v, want tool_calls", finishes)
	}
	if usage == nil || usage.PromptTokens != 100 || usage.PromptTokensDetails == nil || usage.PromptTokensDetails.CachedTokens != 40 || usage.CompletionTokensDetails == nil || usage.CompletionTokensDetails.ReasoningTokens != 5 {
		t.Errorf("usage = %#v", usage)
	}

	embedded, err := api.Embed(context.Background(), EmbeddingCreateParams{Model: "gemini-embedding-001", Input: "hello"})
	if err != nil {
		t.Fatalf("embed failed: %v", err)
	}
	if !strings.Contains(lastURL, "/v1beta/models/gemini-embedding-001:batchEmbedContents") {
		t.Errorf("embed url = %q", lastURL)
	}
	if !reflect.DeepEqual(embedded.Data[0].Embedding, []float64{0.1, 0.2}) {
		t.Errorf("embedding = %#v", embedded.Data[0].Embedding)
	}
	models, err := api.List(context.Background())
	if err != nil {
		t.Fatalf("list failed: %v", err)
	}
	if len(models) != 1 || models[0].ID != "gemini-2.5-flash" {
		t.Errorf("models = %#v", models)
	}
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func intPtr(v int) *int           { return &v }
func floatPtr(v float64) *float64 { return &v }
func strPtr(v string) *string     { return &v }
