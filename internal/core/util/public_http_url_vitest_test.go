// 公网 URL 守卫测试：协议/内网主机拒绝、DNS 私有地址拒绝、逐跳重定向校验。
// 来源：core/util/publicHttpUrl.vitest.ts
package util

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func withLookup(t *testing.T, fn func(host string) ([]net.IP, error)) {
	t.Helper()
	previous := lookupHostIPs
	lookupHostIPs = fn
	t.Cleanup(func() { lookupHostIPs = previous })
}

func TestAssertPublicHTTPURL(t *testing.T) {
	t.Run("rejects non-HTTP protocols and internal hosts", func(t *testing.T) {
		lookupCalled := false
		withLookup(t, func(string) ([]net.IP, error) {
			lookupCalled = true
			return nil, nil
		})
		cases := []struct {
			input string
			want  string
		}{
			{"file:///etc/passwd", "non-HTTP"},
			{"http://127.0.0.1/x", "private or reserved"},
			{"http://localhost/x", "internal host"},
			{"http://169.254.169.254/latest/meta-data", "private or reserved"},
		}
		for _, tc := range cases {
			_, err := AssertPublicHTTPURL(tc.input, PublicURLOptions{})
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.want)) {
				t.Errorf("AssertPublicHTTPURL(%q) err = %v, want %q", tc.input, err, tc.want)
			}
		}
		if lookupCalled {
			t.Error("DNS lookup should not run for literal hosts")
		}
	})

	t.Run("rejects public names that resolve to a private address", func(t *testing.T) {
		withLookup(t, func(string) ([]net.IP, error) {
			return []net.IP{net.ParseIP("10.0.0.5")}, nil
		})
		_, err := AssertPublicHTTPURL("http://example.test/x", PublicURLOptions{})
		if err == nil || !strings.Contains(err.Error(), "private or reserved address") {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("accepts public names resolving to a public address", func(t *testing.T) {
		withLookup(t, func(string) ([]net.IP, error) {
			return []net.IP{net.ParseIP("93.184.216.34")}, nil
		})
		if _, err := AssertPublicHTTPURL("http://example.test/x", PublicURLOptions{}); err != nil {
			t.Errorf("unexpected err: %v", err)
		}
	})
}

func redirectResponse(status int, location string, base *url.URL) *http.Response {
	header := http.Header{}
	if location != "" {
		header.Set("Location", location)
	}
	return &http.Response{
		StatusCode: status,
		Header:     header,
		Body:       io.NopCloser(strings.NewReader("")),
		Request:    &http.Request{URL: base},
	}
}

func TestFetchPublicURL(t *testing.T) {
	ctx := context.Background()

	t.Run("revalidates redirect targets before following them", func(t *testing.T) {
		withLookup(t, func(string) ([]net.IP, error) {
			return []net.IP{net.ParseIP("93.184.216.34")}, nil
		})
		calls := 0
		fetchFn := func(_ context.Context, target *url.URL, _ *HTTPRequestInit) (*http.Response, error) {
			calls++
			return redirectResponse(302, "http://127.0.0.1/admin", target), nil
		}
		_, err := FetchPublicURL(ctx, "http://example.test/start", nil, fetchFn)
		if err == nil || !strings.Contains(err.Error(), "private or reserved") {
			t.Errorf("err = %v", err)
		}
		if calls != 1 {
			t.Errorf("fetch calls = %d, want 1", calls)
		}
	})

	t.Run("accepts a chain of five redirects that ends in a success", func(t *testing.T) {
		withLookup(t, func(string) ([]net.IP, error) {
			return []net.IP{net.ParseIP("93.184.216.34")}, nil
		})
		hop := 0
		fetchFn := func(_ context.Context, target *url.URL, _ *HTTPRequestInit) (*http.Response, error) {
			hop++
			if hop <= 5 {
				return redirectResponse(302, "http://example.test/hop"+string(rune('0'+hop)), target), nil
			}
			return redirectResponse(200, "", target), nil
		}
		response, err := FetchPublicURL(ctx, "http://example.test/start", nil, fetchFn)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != 200 {
			t.Errorf("status = %d, want 200", response.StatusCode)
		}
		if hop != 6 {
			t.Errorf("fetch calls = %d, want 6", hop)
		}
	})

	t.Run("rejects a chain that needs a sixth redirect", func(t *testing.T) {
		withLookup(t, func(string) ([]net.IP, error) {
			return []net.IP{net.ParseIP("93.184.216.34")}, nil
		})
		calls := 0
		fetchFn := func(_ context.Context, target *url.URL, _ *HTTPRequestInit) (*http.Response, error) {
			calls++
			return redirectResponse(302, "http://example.test/loop", target), nil
		}
		_, err := FetchPublicURL(ctx, "http://example.test/start", nil, fetchFn)
		if err == nil || !strings.Contains(err.Error(), "exceeded 5 hops") {
			t.Errorf("err = %v", err)
		}
		if calls != 6 {
			t.Errorf("fetch calls = %d, want 6", calls)
		}
	})

	t.Run("strips sensitive headers on cross-origin redirects", func(t *testing.T) {
		withLookup(t, func(string) ([]net.IP, error) {
			return []net.IP{net.ParseIP("93.184.216.34")}, nil
		})
		var secondHeaders http.Header
		calls := 0
		fetchFn := func(_ context.Context, target *url.URL, init *HTTPRequestInit) (*http.Response, error) {
			calls++
			if calls == 1 {
				return redirectResponse(302, "https://other.test/next", target), nil
			}
			secondHeaders = init.Header
			return redirectResponse(200, "", target), nil
		}
		init := &HTTPRequestInit{
			Header: http.Header{
				"Authorization": []string{"Bearer secret"},
				"X-Test":        []string{"keep"},
			},
		}
		if _, err := FetchPublicURL(ctx, "http://example.test/start", init, fetchFn); err != nil {
			t.Fatal(err)
		}
		if secondHeaders.Get("Authorization") != "" {
			t.Errorf("authorization header leaked: %v", secondHeaders)
		}
		if secondHeaders.Get("X-Test") != "keep" {
			t.Errorf("unrelated header dropped: %v", secondHeaders)
		}
	})
}
