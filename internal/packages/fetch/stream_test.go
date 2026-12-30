// 流式解析测试：SSE 行解析、逐行 JSON、错误处理与中断行为。
//
// 来源：packages/fetch/src/stream.test.ts
package fetch

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func mockResponse(body io.Reader) *Response {
	return &Response{Response: &http.Response{StatusCode: 200, Body: io.NopCloser(body)}}
}

func collectSse(resp *Response) ([]any, error) {
	results := []any{}
	for data, err := range StreamSse(resp) {
		if err != nil {
			return results, err
		}
		results = append(results, data)
	}
	return results, nil
}

func collectJSON(resp *Response) ([]any, error) {
	results := []any{}
	for data, err := range StreamJSON(resp) {
		if err != nil {
			return results, err
		}
		results = append(results, data)
	}
	return results, nil
}

func TestStreamSse(t *testing.T) {
	t.Run("yields parsed SSE data objects that ends with data:[DONE]", func(t *testing.T) {
		body := "data: {\"foo\": \"bar\"}\n\ndata: {\"baz\": 42}\n\ndata:[DONE]\n\n"
		results, err := collectSse(mockResponse(strings.NewReader(body)))
		if err != nil {
			t.Fatal(err)
		}
		want := []any{map[string]any{"foo": "bar"}, map[string]any{"baz": float64(42)}}
		if !reflect.DeepEqual(results, want) {
			t.Errorf("got %v, want %v", results, want)
		}
	})

	t.Run("yields parsed SSE data objects that ends with data: [DONE]", func(t *testing.T) {
		body := "data: {\"foo\": \"bar\"}\n\ndata: {\"baz\": 42}\n\ndata: [DONE]\n\n"
		results, err := collectSse(mockResponse(strings.NewReader(body)))
		if err != nil {
			t.Fatal(err)
		}
		want := []any{map[string]any{"foo": "bar"}, map[string]any{"baz": float64(42)}}
		if !reflect.DeepEqual(results, want) {
			t.Errorf("got %v, want %v", results, want)
		}
	})

	pingCases := []struct {
		name   string
		chunks []string
	}{
		{"a leading ping", []string{": ping\n\ndata: {\"foo\":\"bar\"}\n\ndata: {\"baz\":42}\n\n"}},
		{"an interleaved ping", []string{"data: {\"foo\":\"bar\"}\n\n: ping\n\ndata: {\"baz\":42}\n\n"}},
		{"a ping split across chunks", []string{": pi", "ng\n\ndata: {\"foo\":\"bar\"}\n\ndata: {\"baz\":42}\n\n"}},
		{"consecutive pings", []string{": ping\n\n: ping\n\ndata: {\"foo\":\"bar\"}\n\ndata: {\"baz\":42}\n\n"}},
		{"a trailing ping", []string{"data: {\"foo\":\"bar\"}\n\ndata: {\"baz\":42}\n\n: ping\n\n"}},
		{"another comment", []string{": heartbeat\n\ndata: {\"foo\":\"bar\"}\n\ndata: {\"baz\":42}\n\n"}},
	}
	for _, tc := range pingCases {
		t.Run("keeps draining data after "+tc.name, func(t *testing.T) {
			body := strings.Join(tc.chunks, "")
			results, err := collectSse(mockResponse(strings.NewReader(body)))
			if err != nil {
				t.Fatal(err)
			}
			want := []any{map[string]any{"foo": "bar"}, map[string]any{"baz": float64(42)}}
			if !reflect.DeepEqual(results, want) {
				t.Errorf("got %v, want %v", results, want)
			}
		})
	}

	t.Run("throws on malformed JSON", func(t *testing.T) {
		body := "data: {\"foo\": \"bar\"\n\ndata:[DONE]\n\n"
		for _, err := range StreamSse(mockResponse(strings.NewReader(body))) {
			if err == nil {
				continue
			}
			if !strings.Contains(err.Error(), "Malformed JSON") {
				t.Errorf("unexpected error: %v", err)
			}
			return
		}
		t.Error("expected error")
	})
}

type cancelAfterReader struct {
	data []byte
	done bool
}

func (r *cancelAfterReader) Read(p []byte) (int, error) {
	if !r.done {
		r.done = true
		n := copy(p, r.data)
		return n, nil
	}
	return 0, context.Canceled
}

func (r *cancelAfterReader) Close() error { return nil }

func TestStreamJSON(t *testing.T) {
	t.Run("yields the final JSON object even without a trailing newline", func(t *testing.T) {
		resp := mockResponse(strings.NewReader("{\"foo\":\"bar\"}\n{\"baz\":42}"))
		results, err := collectJSON(resp)
		if err != nil {
			t.Fatal(err)
		}
		want := []any{map[string]any{"foo": "bar"}, map[string]any{"baz": float64(42)}}
		if !reflect.DeepEqual(results, want) {
			t.Errorf("got %v, want %v", results, want)
		}
	})

	t.Run("reports malformed JSON in the final buffer", func(t *testing.T) {
		resp := mockResponse(strings.NewReader("{\"foo\":"))
		var gotErr error
		for _, err := range StreamJSON(resp) {
			if err != nil {
				gotErr = err
				break
			}
		}
		if gotErr == nil || gotErr.Error() != `Malformed JSON sent from server: {"foo":` {
			t.Errorf("got error %v", gotErr)
		}
	})

	t.Run("discards an incomplete final buffer when the request is aborted", func(t *testing.T) {
		reader := &cancelAfterReader{data: []byte("{\"foo\":\"bar\"}\n{\"baz\":")}
		resp := &Response{Response: &http.Response{StatusCode: 200, Body: reader}}
		results := []any{}
		var gotErr error
		for data, err := range StreamJSON(resp) {
			if err != nil {
				gotErr = err
				break
			}
			results = append(results, data)
		}
		if gotErr != nil {
			t.Fatalf("unexpected error: %v", gotErr)
		}
		want := []any{map[string]any{"foo": "bar"}}
		if !reflect.DeepEqual(results, want) {
			t.Errorf("got %v, want %v", results, want)
		}
	})
}

func TestParseDataLine(t *testing.T) {
	t.Run("parses valid JSON with data: prefix", func(t *testing.T) {
		got, err := ParseDataLine(`data: {"message":"hello","status":"ok"}`)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"message": "hello", "status": "ok"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v", got)
		}
	})

	t.Run("parses valid JSON with data: prefix no space", func(t *testing.T) {
		got, err := ParseDataLine(`data:{"message":"hello","status":"ok"}`)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"message": "hello", "status": "ok"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v", got)
		}
	})

	t.Run("throws for malformed JSON", func(t *testing.T) {
		if _, err := ParseDataLine("data: {invalid json}"); err == nil || !strings.Contains(err.Error(), "Malformed JSON sent from server") {
			t.Errorf("unexpected error: %v", err)
		}
	})

	t.Run("throws when data contains error field", func(t *testing.T) {
		_, err := ParseDataLine(`data: {"error":"something went wrong"}`)
		if err == nil || err.Error() != `Error streaming response: "something went wrong"` {
			t.Errorf("unexpected error: %v", err)
		}
	})

	t.Run("throws when data contains error object with message", func(t *testing.T) {
		_, err := ParseDataLine(`data: {"error":{"message":"detailed error message"}}`)
		if err == nil || err.Error() != "Error streaming response: detailed error message" {
			t.Errorf("unexpected error: %v", err)
		}
	})

	t.Run("handles empty objects", func(t *testing.T) {
		got, err := ParseDataLine("data: {}")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, map[string]any{}) {
			t.Errorf("got %v", got)
		}
	})

	t.Run("handles arrays", func(t *testing.T) {
		got, err := ParseDataLine("data: [1,2,3]")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, []any{float64(1), float64(2), float64(3)}) {
			t.Errorf("got %v", got)
		}
	})

	t.Run("handles nested objects", func(t *testing.T) {
		got, err := ParseDataLine(`data: {"user":{"name":"John","age":30}}`)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"user": map[string]any{"name": "John", "age": float64(30)}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v", got)
		}
	})
}
