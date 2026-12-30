// Fetch URL 守卫与受守卫抓取的重定向处理测试。
//
// 来源：core/tools/fetchUrlGuard.vitest.ts
package tools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestURLGuard(t *testing.T) {
	t.Run("reads ordinary pages, including a dev server", func(t *testing.T) {
		for _, rawURL := range []string{
			"https://example.com/docs",
			"http://127.0.0.1:8080/index.html",
			"http://localhost:3000",
			"http://192.168.1.10:8443/wiki",
		} {
			if got := URLRefusal(rawURL); got != "" {
				t.Errorf("%s: expected allowed, got %q", rawURL, got)
			}
		}
	})

	t.Run("refuses a scheme that is not http", func(t *testing.T) {
		for _, rawURL := range []string{
			"file:///etc/passwd",
			"data:text/html,<h1>x</h1>",
			"ftp://example.com/file",
		} {
			if got := URLRefusal(rawURL); !strings.Contains(got, "http and https") {
				t.Errorf("%s: expected scheme refusal, got %q", rawURL, got)
			}
		}
	})

	t.Run("refuses the addresses cloud metadata answers on", func(t *testing.T) {
		for _, rawURL := range []string{
			"http://169.254.169.254/latest/meta-data/",
			"http://[fe80::1]/",
			"http://metadata.google.internal/computeMetadata",
			"http://0.0.0.0:8080/",
		} {
			if got := URLRefusal(rawURL); !strings.Contains(got, "metadata") {
				t.Errorf("%s: expected metadata refusal, got %q", rawURL, got)
			}
		}
	})

	t.Run("refuses something that is not a URL at all", func(t *testing.T) {
		for _, rawURL := range []string{"example.com/docs", ""} {
			if got := URLRefusal(rawURL); !strings.Contains(got, "absolute URL") {
				t.Errorf("%q: expected absolute URL refusal, got %q", rawURL, got)
			}
		}
	})
}

type recordingBody struct {
	cancelled bool
}

func (b *recordingBody) Read([]byte) (int, error) { return 0, io.EOF }
func (b *recordingBody) Close() error {
	b.cancelled = true
	return nil
}

func TestCreateGuardedFetch(t *testing.T) {
	t.Run("releases redirect bodies and strips credentials across origins", func(t *testing.T) {
		body := &recordingBody{}
		calls := 0
		var secondInit *FetchRequestInit
		inner := func(_ context.Context, target string, init *FetchRequestInit) (*http.Response, error) {
			calls++
			switch calls {
			case 1:
				header := http.Header{}
				header.Set("Location", "https://other.example/page")
				return &http.Response{StatusCode: 302, Header: header, Body: body}, nil
			default:
				secondInit = init
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("ok"))}, nil
			}
		}
		guarded := CreateGuardedFetch(inner)
		headers := http.Header{}
		headers.Set("Authorization", "Bearer test")
		headers.Set("Cookie", "test=value")
		headers.Set("Accept", "text/html")
		if _, err := guarded(context.Background(), "https://example.com/start", &FetchRequestInit{Headers: headers}); err != nil {
			t.Fatalf("guarded fetch failed: %v", err)
		}
		if !body.cancelled {
			t.Fatal("expected redirect body to be cancelled")
		}
		if secondInit == nil {
			t.Fatal("expected a second request")
		}
		if secondInit.Headers.Get("Authorization") != "" {
			t.Fatal("expected authorization header stripped")
		}
		if secondInit.Headers.Get("Cookie") != "" {
			t.Fatal("expected cookie header stripped")
		}
		if secondInit.Headers.Get("Accept") != "text/html" {
			t.Fatalf("expected accept header kept, got %q", secondInit.Headers.Get("Accept"))
		}
	})

	t.Run("bounds a redirect loop", func(t *testing.T) {
		calls := 0
		inner := func(_ context.Context, _ string, _ *FetchRequestInit) (*http.Response, error) {
			calls++
			header := http.Header{}
			header.Set("Location", "/loop")
			return &http.Response{StatusCode: 302, Header: header, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		_, err := CreateGuardedFetch(inner)(context.Background(), "https://example.com/loop", nil)
		if err == nil || !strings.Contains(err.Error(), "too many redirects") {
			t.Fatalf("expected too many redirects, got %v", err)
		}
		if calls != 6 {
			t.Fatalf("expected 6 attempts, got %d", calls)
		}
	})

	okInner := func(_ context.Context, _ string, _ *FetchRequestInit) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	}

	t.Run("lets an ordinary page through", func(t *testing.T) {
		response, err := CreateGuardedFetch(okInner)(context.Background(), "https://example.com/docs", nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if response.StatusCode != 200 {
			t.Fatalf("expected 200, got %d", response.StatusCode)
		}
	})

	t.Run("refuses a URL that fails the guard", func(t *testing.T) {
		_, err := CreateGuardedFetch(okInner)(context.Background(), "http://169.254.169.254/latest/meta-data/", nil)
		if err == nil || !strings.Contains(err.Error(), "metadata") {
			t.Fatalf("expected metadata refusal, got %v", err)
		}
	})

	t.Run("refuses a redirect that lands on a guarded address", func(t *testing.T) {
		inner := func(_ context.Context, target string, _ *FetchRequestInit) (*http.Response, error) {
			if target == "https://example.com/redirect" {
				header := http.Header{}
				header.Set("Location", "http://169.254.169.254/latest/meta-data/")
				return &http.Response{StatusCode: 302, Header: header, Body: io.NopCloser(strings.NewReader(""))}, nil
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		_, err := CreateGuardedFetch(inner)(context.Background(), "https://example.com/redirect", nil)
		if err == nil || !strings.Contains(err.Error(), "metadata") {
			t.Fatalf("expected metadata refusal, got %v", err)
		}
	})

	t.Run("follows an allowed redirect chain", func(t *testing.T) {
		inner := func(_ context.Context, target string, _ *FetchRequestInit) (*http.Response, error) {
			if target == "https://example.com/start" {
				header := http.Header{}
				header.Set("Location", "https://example.com/final")
				return &http.Response{StatusCode: 302, Header: header, Body: io.NopCloser(strings.NewReader(""))}, nil
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		response, err := CreateGuardedFetch(inner)(context.Background(), "https://example.com/start", nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if response.StatusCode != 200 {
			t.Fatalf("expected 200, got %d", response.StatusCode)
		}
	})
}
