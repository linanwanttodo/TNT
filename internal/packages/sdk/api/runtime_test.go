// 文件说明：runtime.go 的自检测试（配置默认值、JSON MIME 判断、查询串序列化、
// 响应包装与中间件链）。
// 来源：packages/sdk/typescript/api/src/runtime.ts（TS 侧无对应测试，按行为补自检）
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBasePathDefault(t *testing.T) {
	if got := NewConfiguration(ConfigurationParameters{}).BasePath(); got != BasePath {
		t.Fatalf("basePath = %q, want %q", got, BasePath)
	}
	if got := NewConfiguration(ConfigurationParameters{BasePath: "/v1"}).BasePath(); got != "/v1" {
		t.Fatalf("basePath = %q, want /v1", got)
	}
}

func TestIsJSONMime(t *testing.T) {
	b := NewBaseAPI(nil)
	cases := []struct {
		mime string
		want bool
	}{
		{"application/json", true},
		{"application/json; charset=UTF8", true},
		{"APPLICATION/JSON", true},
		{"application/vnd.company+json", true},
		{"text/plain", false},
		{"", false},
	}
	for _, c := range cases {
		if got := b.IsJSONMime(c.mime); got != c.want {
			t.Errorf("IsJSONMime(%q) = %v, want %v", c.mime, got, c.want)
		}
	}
}

func TestQuerystring(t *testing.T) {
	got := Querystring(HTTPQuery{
		"a": "x y",
		"b": []any{1, 2},
		"c": map[string]any{"d": "e"},
	})
	want := "a=x%20y&b=1&b=2&c%5Bd%5D=e"
	if got != want {
		t.Fatalf("Querystring = %q, want %q", got, want)
	}
}

func TestQuerystringScalars(t *testing.T) {
	got := Querystring(HTTPQuery{"flag": true, "n": 3, "none": nil})
	want := "flag=true&n=3&none=null"
	if got != want {
		t.Fatalf("Querystring = %q, want %q", got, want)
	}
}

func TestExistsAndMapValues(t *testing.T) {
	data := map[string]any{"a": 1, "b": nil}
	if !Exists(data, "a") || Exists(data, "b") || Exists(data, "c") {
		t.Fatalf("Exists mismatch")
	}
	out := MapValues(data, func(v any) any { return v })
	if len(out) != 2 {
		t.Fatalf("MapValues len = %d, want 2", len(out))
	}
}

func TestCanConsumeForm(t *testing.T) {
	if !CanConsumeForm([]Consume{{ContentType: "application/json"}, {ContentType: "multipart/form-data"}}) {
		t.Fatalf("expected form consumption")
	}
	if CanConsumeForm([]Consume{{ContentType: "application/json"}}) {
		t.Fatalf("unexpected form consumption")
	}
}

func TestJSONApiResponseValue(t *testing.T) {
	raw := &http.Response{Body: io.NopCloser(strings.NewReader(`{"url":"https://pay.example"}`))}
	resp := NewJSONApiResponse(raw, func(v any) string {
		m, _ := v.(map[string]any)
		s, _ := m["url"].(string)
		return s
	})
	first, err := resp.Value()
	if err != nil || first != "https://pay.example" {
		t.Fatalf("Value = %q, %v", first, err)
	}
	// 响应体可重复读取。
	second, err := resp.Value()
	if err != nil || second != "https://pay.example" {
		t.Fatalf("second Value = %q, %v", second, err)
	}
}

func TestBaseAPIRequestAndMiddleware(t *testing.T) {
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.RequestURI()
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	var preRan, postRan bool
	cfg := NewConfiguration(ConfigurationParameters{
		BasePath: srv.URL,
		Headers:  HTTPHeaders{"X-Test": "1"},
		AccessToken: func(name string, scopes []string) (string, error) {
			if name != "apiKeyAuth" {
				t.Errorf("token name = %q", name)
			}
			return "tok", nil
		},
	})
	base := NewBaseAPI(cfg).WithPreMiddleware(func(ctx context.Context, c RequestContext) (*FetchParams, error) {
		preRan = true
		return nil, nil
	}).WithPostMiddleware(func(ctx context.Context, c ResponseContext) (*http.Response, error) {
		postRan = true
		return nil, nil
	})
	headers := HTTPHeaders{"Authorization": "Bearer tok"}
	_, err := base.Request(context.Background(), RequestOpts{
		Path:    "/x",
		Method:  "GET",
		Headers: headers,
		Query:   HTTPQuery{"q": "1"},
	})
	if err != nil {
		t.Fatalf("Request error: %v", err)
	}
	if gotPath != "/x?q=1" {
		t.Errorf("path = %q", gotPath)
	}
	if gotAuth != "Bearer tok" {
		t.Errorf("auth = %q", gotAuth)
	}
	if !preRan || !postRan {
		t.Errorf("middleware pre=%v post=%v", preRan, postRan)
	}
	// 原实例未被中间件污染。
	if len(NewBaseAPI(cfg).middleware) != 0 {
		t.Errorf("original middleware mutated")
	}
}

func TestBaseAPIRequestErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	base := NewBaseAPI(NewConfiguration(ConfigurationParameters{BasePath: srv.URL}))
	_, err := base.Request(context.Background(), RequestOpts{Path: "/x", Method: "GET"})
	if err == nil {
		t.Fatal("expected ResponseError")
	}
	var re *ResponseError
	if !errors.As(err, &re) {
		t.Fatalf("err = %T, want *ResponseError", err)
	}
	if re.Response == nil || re.Response.StatusCode != 500 {
		t.Fatalf("response status = %v", re.Response)
	}
}

func TestBaseAPIJSONBodySerialization(t *testing.T) {
	var gotBody map[string]any
	var gotContentType string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("Content-Type")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	base := NewBaseAPI(NewConfiguration(ConfigurationParameters{BasePath: srv.URL}))
	_, err := base.Request(context.Background(), RequestOpts{
		Path:    "/x",
		Method:  "POST",
		Headers: HTTPHeaders{"Content-Type": "application/json"},
		Body:    map[string]any{"a": 1},
	})
	if err != nil {
		t.Fatalf("Request error: %v", err)
	}
	if gotContentType != "application/json" || gotBody["a"] != float64(1) {
		t.Fatalf("body=%v contentType=%q", gotBody, gotContentType)
	}
}
