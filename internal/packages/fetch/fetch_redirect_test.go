// 重定向头处理测试：同源保留敏感头、跨端口/跨主机剥离、非法目标拒绝。
//
// 来源：packages/fetch/src/fetch.redirect.test.ts
package fetch

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/config_types"
)

var sensitiveHeaders = map[string]string{
	"Authorization":       "Bearer secret-token",
	"Proxy-Authorization": "Basic cHJveHktc2VjcmV0",
	"Cookie":              "session=secret-cookie",
	"Cookie2":             "session2=secret-cookie-2",
	"X-API-Key":           "secret-api-key",
	"X-Custom-Header":     "custom-value",
}

var sensitiveHeaderNames = []string{
	"authorization",
	"proxy-authorization",
	"cookie",
	"cookie2",
	"x-api-key",
}

var redirectRequestOptions = &config_types.RequestOptions{NoProxy: []string{"127.0.0.1", "localhost"}}

type echoPayload struct {
	Method  string              `json:"method"`
	URL     string              `json:"url"`
	Headers map[string][]string `json:"headers"`
}

func echoHeaders(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Request-Id", "test-request-id")
	json.NewEncoder(w).Encode(echoPayload{Method: r.Method, URL: r.URL.RequestURI(), Headers: r.Header})
}

func readEcho(t *testing.T, resp *Response) echoPayload {
	t.Helper()
	var payload echoPayload
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	return payload
}

func firstHeader(headers map[string][]string, name string) string {
	for k, v := range headers {
		if strings.EqualFold(k, name) && len(v) > 0 {
			return v[0]
		}
	}
	return ""
}

func startRedirectServers(t *testing.T) (*httptest.Server, *httptest.Server) {
	t.Helper()
	var destination *httptest.Server
	var origin *httptest.Server

	destination = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		echoHeaders(w, r)
	}))
	t.Cleanup(destination.Close)

	origin = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/same-origin/start":
			w.Header().Set("Location", "/target")
			w.WriteHeader(302)
		case "/dir/relative-start":
			w.Header().Set("Location", "../target")
			w.WriteHeader(302)
		case "/cross-port/start":
			w.Header().Set("Location", destination.URL+"/target")
			w.WriteHeader(302)
		case "/cross-host/start":
			// 同端口不同主机名：localhost 与 127.0.0.1 视为跨源
			_, port, _ := strings.Cut(origin.URL, "127.0.0.1")
			w.Header().Set("Location", fmt.Sprintf("http://localhost%s/target", port))
			w.WriteHeader(302)
		case "/invalid-location":
			w.Header().Set("Location", "http://[::1")
			w.WriteHeader(302)
		case "/unsupported-scheme":
			w.Header().Set("Location", "file:///etc/passwd")
			w.WriteHeader(302)
		case "/credentials":
			w.Header().Set("Location", "http://user:pass@127.0.0.1:1/target")
			w.WriteHeader(302)
		case "/target":
			echoHeaders(w, r)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(origin.Close)
	return origin, destination
}

func TestRedirectOriginHelpers(t *testing.T) {
	t.Run("compares scheme, host, and port", func(t *testing.T) {
		a, _ := url.Parse("https://example.test:443/a")
		b, _ := url.Parse("https://example.test/b")
		if !IsSameOriginURL(a, b) {
			t.Error("default port should match")
		}
		a, _ = url.Parse("https://example.test/a")
		b, _ = url.Parse("http://example.test/a")
		if IsSameOriginURL(a, b) {
			t.Error("different schemes should not match")
		}
		a, _ = url.Parse("https://example.test:444/a")
		b, _ = url.Parse("https://example.test/a")
		if IsSameOriginURL(a, b) {
			t.Error("different ports should not match")
		}
		a, _ = url.Parse("https://sub.example.test/a")
		b, _ = url.Parse("https://example.test/a")
		if IsSameOriginURL(a, b) {
			t.Error("different hosts should not match")
		}
	})

	t.Run("drops sensitive headers and Host only for cross-origin redirects", func(t *testing.T) {
		withHost := map[string]string{"Host": "example.test"}
		for k, v := range sensitiveHeaders {
			withHost[k] = v
		}
		sameOrigin := PrepareRedirectHeaders(withHost, true)
		if _, ok := sameOrigin["Host"]; ok {
			t.Error("Host should be dropped")
		}
		if sameOrigin["Authorization"] != sensitiveHeaders["Authorization"] ||
			sameOrigin["X-API-Key"] != sensitiveHeaders["X-API-Key"] ||
			sameOrigin["Cookie"] != sensitiveHeaders["Cookie"] {
			t.Error("sensitive headers should be preserved same-origin")
		}
		crossOrigin := PrepareRedirectHeaders(withHost, false)
		if _, ok := crossOrigin["Host"]; ok {
			t.Error("Host should be dropped")
		}
		for _, name := range []string{"Authorization", "Proxy-Authorization", "Cookie", "Cookie2", "X-API-Key"} {
			if _, ok := crossOrigin[name]; ok {
				t.Errorf("%s should be dropped cross-origin", name)
			}
		}
		if crossOrigin["X-Custom-Header"] != sensitiveHeaders["X-Custom-Header"] {
			t.Error("custom header should be preserved")
		}
	})

	t.Run("resolves relative redirects and rejects unsafe targets", func(t *testing.T) {
		base, _ := url.Parse("https://example.test/api/v1/start")
		target, err := ResolveRedirectURL("../target", base)
		if err != nil || target.String() != "https://example.test/api/target" {
			t.Errorf("got %v %v", target, err)
		}
		if _, err := ResolveRedirectURL("http://[::1", base); err == nil || !strings.Contains(err.Error(), "Invalid redirect URL") {
			t.Errorf("unexpected err %v", err)
		}
		if _, err := ResolveRedirectURL("file:///etc/passwd", base); err == nil || !strings.Contains(err.Error(), "Unsupported redirect URL protocol") {
			t.Errorf("unexpected err %v", err)
		}
		if _, err := ResolveRedirectURL("https://user:pass@example.test/target", base); err == nil || !strings.Contains(err.Error(), "embedded credentials") {
			t.Errorf("unexpected err %v", err)
		}
	})
}

func TestFetchwithRequestOptionsRedirectHeaderHandling(t *testing.T) {
	t.Run("preserves sensitive headers on a same-origin redirect", func(t *testing.T) {
		origin, _ := startRedirectServers(t)
		resp, err := FetchwithRequestOptions(origin.URL+"/same-origin/start", &RequestInit{Headers: sensitiveHeaders}, redirectRequestOptions)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 || !resp.Redirected() || resp.URL != origin.URL+"/target" {
			t.Fatalf("status=%d redirected=%v url=%s", resp.StatusCode, resp.Redirected(), resp.URL)
		}
		data := readEcho(t, resp)
		if data.URL != "/target" {
			t.Errorf("url = %s", data.URL)
		}
		for _, name := range []string{"Authorization", "Proxy-Authorization", "Cookie", "Cookie2", "X-API-Key", "X-Custom-Header"} {
			if got := firstHeader(data.Headers, name); got != sensitiveHeaders[name] {
				t.Errorf("%s = %q, want %q", name, got, sensitiveHeaders[name])
			}
		}
	})

	t.Run("preserves sensitive headers on a relative redirect", func(t *testing.T) {
		origin, _ := startRedirectServers(t)
		resp, err := FetchwithRequestOptions(origin.URL+"/dir/relative-start", &RequestInit{Headers: sensitiveHeaders}, redirectRequestOptions)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 || !resp.Redirected() || resp.URL != origin.URL+"/target" {
			t.Fatalf("status=%d redirected=%v url=%s", resp.StatusCode, resp.Redirected(), resp.URL)
		}
		data := readEcho(t, resp)
		if data.URL != "/target" {
			t.Errorf("url = %s", data.URL)
		}
		if firstHeader(data.Headers, "Authorization") != sensitiveHeaders["Authorization"] {
			t.Error("Authorization not preserved")
		}
	})

	t.Run("strips sensitive headers on a cross-port redirect", func(t *testing.T) {
		origin, destination := startRedirectServers(t)
		resp, err := FetchwithRequestOptions(origin.URL+"/cross-port/start", &RequestInit{Headers: sensitiveHeaders}, redirectRequestOptions)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 || resp.URL != destination.URL+"/target" {
			t.Fatalf("status=%d url=%s", resp.StatusCode, resp.URL)
		}
		data := readEcho(t, resp)
		for _, name := range sensitiveHeaderNames {
			if got := firstHeader(data.Headers, name); got != "" {
				t.Errorf("%s should be absent, got %q", name, got)
			}
		}
		if firstHeader(data.Headers, "X-Custom-Header") != sensitiveHeaders["X-Custom-Header"] {
			t.Error("custom header should be preserved")
		}
	})

	t.Run("strips sensitive headers on a cross-host redirect", func(t *testing.T) {
		origin, _ := startRedirectServers(t)
		resp, err := FetchwithRequestOptions(origin.URL+"/cross-host/start", &RequestInit{Headers: sensitiveHeaders}, redirectRequestOptions)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 || !strings.HasPrefix(resp.URL, "http://localhost") || !strings.HasSuffix(resp.URL, "/target") {
			t.Fatalf("status=%d url=%s", resp.StatusCode, resp.URL)
		}
		data := readEcho(t, resp)
		for _, name := range sensitiveHeaderNames {
			if got := firstHeader(data.Headers, name); got != "" {
				t.Errorf("%s should be absent, got %q", name, got)
			}
		}
	})

	t.Run("rejects invalid, non-http, and credentialed redirect targets", func(t *testing.T) {
		origin, _ := startRedirectServers(t)
		cases := []struct {
			path string
			want string
		}{
			{"/invalid-location", "Invalid redirect URL"},
			{"/unsupported-scheme", "Unsupported redirect URL protocol"},
			{"/credentials", "embedded credentials"},
		}
		for _, tc := range cases {
			_, err := FetchwithRequestOptions(origin.URL+tc.path, &RequestInit{}, redirectRequestOptions)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%s: got err %v, want substring %q", tc.path, err, tc.want)
			}
		}
	})
}
