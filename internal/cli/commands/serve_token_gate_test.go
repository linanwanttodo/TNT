// serve 令牌门测试：哪些 host 可匿名（仅精确 loopback 名），以及受保护请求必须携带令牌。
//
// 来源：extensions/cli/src/commands/serve.tokenGate.test.ts
package commands

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func withEnglishLocale(t *testing.T) {
	t.Helper()
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })
}

func TestIsLoopbackServeHostAcceptsOnlyExactLoopbackNames(t *testing.T) {
	cases := []struct {
		host string
		want bool
	}{
		{"", true},
		{"127.0.0.1", true},
		{"localhost", true},
		{"::1", true},
		{"LOCALHOST", true},
		{"127.0.0.2", false},
		{"0.0.0.0", false},
		{"192.168.1.5", false},
		{"[::]", false},
	}
	for _, tc := range cases {
		if got := IsLoopbackServeHost(tc.host); got != tc.want {
			t.Errorf("IsLoopbackServeHost(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
}

func TestServeTokenRefusalRequiresTokenBeyondLoopback(t *testing.T) {
	withEnglishLocale(t)
	refusal := ServeTokenRefusal("0.0.0.0", "")
	if refusal == nil {
		t.Fatal("non-loopback bind without token must be refused")
	}
	if !strings.Contains(*refusal, "TNT_SERVE_TOKEN") || !strings.Contains(*refusal, "0.0.0.0") {
		t.Fatalf("refusal = %q", *refusal)
	}
	if refusal := ServeTokenRefusal("0.0.0.0", "s3cret"); refusal != nil {
		t.Fatalf("refusal = %q, want nil", *refusal)
	}
	if refusal := ServeTokenRefusal("127.0.0.1", ""); refusal != nil {
		t.Fatalf("refusal = %q, want nil", *refusal)
	}
	if refusal := ServeTokenRefusal("", ""); refusal != nil {
		t.Fatalf("refusal = %q, want nil", *refusal)
	}
}

func runServeGate(t *testing.T, handler func(http.Handler) http.Handler, buildRequest func() *http.Request) (int, bool) {
	t.Helper()
	nextCalled := false
	wrapped := handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusOK)
	}))
	recorder := httptest.NewRecorder()
	wrapped.ServeHTTP(recorder, buildRequest())
	return recorder.Code, nextCalled
}

func TestServeTokenGatePassesValidAndRejectsRest(t *testing.T) {
	withEnglishLocale(t)
	handler := ServeTokenGateHandler("s3cret")

	allowedCases := []struct {
		name string
		req  func() *http.Request
	}{
		{name: "bearer", req: func() *http.Request {
			req := httptest.NewRequest(http.MethodGet, "/state", nil)
			req.Header.Set("Authorization", "Bearer s3cret")
			return req
		}},
		{name: "query", req: func() *http.Request {
			return httptest.NewRequest(http.MethodGet, "/state?token=s3cret", nil)
		}},
		{name: "cookie", req: func() *http.Request {
			req := httptest.NewRequest(http.MethodGet, "/state", nil)
			req.Header.Set("Cookie", "tnt_serve_token=s3cret")
			return req
		}},
	}
	for _, tc := range allowedCases {
		t.Run(tc.name, func(t *testing.T) {
			status, nextCalled := runServeGate(t, handler, tc.req)
			if status == http.StatusUnauthorized || !nextCalled {
				t.Fatalf("status = %d, next = %v; want allowed", status, nextCalled)
			}
		})
	}

	deniedCases := []struct {
		name string
		req  func() *http.Request
	}{
		{name: "empty", req: func() *http.Request { return httptest.NewRequest(http.MethodGet, "/state", nil) }},
		{name: "wrong bearer token", req: func() *http.Request {
			req := httptest.NewRequest(http.MethodGet, "/state", nil)
			req.Header.Set("Authorization", "Bearer wrong")
			return req
		}},
		{name: "missing bearer prefix", req: func() *http.Request {
			req := httptest.NewRequest(http.MethodGet, "/state", nil)
			req.Header.Set("Authorization", "s3cret")
			return req
		}},
		{name: "wrong query token", req: func() *http.Request {
			return httptest.NewRequest(http.MethodGet, "/state?token=wrong", nil)
		}},
		{name: "wrong cookie", req: func() *http.Request {
			req := httptest.NewRequest(http.MethodGet, "/state", nil)
			req.Header.Set("Cookie", "tnt_serve_token=wrong")
			return req
		}},
	}
	for _, tc := range deniedCases {
		t.Run(tc.name, func(t *testing.T) {
			status, nextCalled := runServeGate(t, handler, tc.req)
			if nextCalled {
				t.Fatalf("next should not be called for %s", tc.name)
			}
			if status != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", status)
			}
		})
	}
}
