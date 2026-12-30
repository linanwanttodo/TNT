// favicon 抓取的 parity 测试（用假 fetch 响应，不依赖网络）。
// 来源：core/util/fetchFavicon.vitest.ts
package util

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func makeResponse(status int, body string, contentType string) *http.Response {
	header := http.Header{}
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}
	return &http.Response{
		StatusCode: status,
		Header:     header,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("url.Parse(%q): %v", raw, err)
	}
	return parsed
}

func TestFindFaviconPathCases(t *testing.T) {
	cases := []struct {
		name       string
		html       string
		status     int
		fetchErr   error
		want       string
		wantAbsent bool
	}{
		{
			name:   "absolute favicon link",
			html:   `<html><head><link rel="icon" href="/favicon.ico"></head><body></body></html>`,
			status: 200,
			want:   "https://example.com/favicon.ico",
		},
		{
			name:   "relative favicon link",
			html:   `<html><head><link rel="icon" href="favicon.ico"></head><body></body></html>`,
			status: 200,
			want:   "https://example.com/favicon.ico",
		},
		{
			name:       "no favicon link present",
			html:       `<html><head></head><body></body></html>`,
			status:     200,
			wantAbsent: true,
		},
		{
			name:       "fetch error handled",
			fetchErr:   errors.New("Network error"),
			wantAbsent: true,
		},
		{
			name:       "non-OK response",
			status:     404,
			wantAbsent: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calledWith []string
			fetchFn := func(ctx context.Context, rawURL string) (*http.Response, error) {
				calledWith = append(calledWith, rawURL)
				if tc.fetchErr != nil {
					return nil, tc.fetchErr
				}
				return makeResponse(tc.status, tc.html, "text/html"), nil
			}
			got := FindFaviconPath(context.Background(), mustParseURL(t, "https://example.com"), fetchFn)
			if len(calledWith) != 1 || calledWith[0] != "https://example.com" {
				t.Fatalf("fetch calls = %v, want [https://example.com]", calledWith)
			}
			if tc.wantAbsent {
				if got != nil {
					t.Fatalf("FindFaviconPath = %v, want nil", *got)
				}
				return
			}
			if got == nil || *got != tc.want {
				t.Fatalf("FindFaviconPath = %v, want %q", got, tc.want)
			}
		})
	}
}

func TestGetFaviconBase64Cases(t *testing.T) {
	iconData := "icon data"
	expectedBase64 := base64.StdEncoding.EncodeToString([]byte(iconData))

	cases := []struct {
		name        string
		contentType string
		status      int
		fetchErr    error
		want        string
		wantAbsent  bool
	}{
		{
			name:        "returns base64 data URI",
			contentType: "image/png",
			status:      200,
			want:        "data:image/png;base64," + expectedBase64,
		},
		{
			name:        "default mime type when header missing",
			contentType: "",
			status:      200,
			want:        "data:image/x-icon;base64," + expectedBase64,
		},
		{
			name:       "fetch error handled",
			fetchErr:   errors.New("Network error"),
			wantAbsent: true,
		},
		{
			name:       "non-OK response",
			status:     404,
			wantAbsent: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calledWith []string
			fetchFn := func(ctx context.Context, rawURL string) (*http.Response, error) {
				calledWith = append(calledWith, rawURL)
				if tc.fetchErr != nil {
					return nil, tc.fetchErr
				}
				return makeResponse(tc.status, iconData, tc.contentType), nil
			}
			faviconURL := "https://example.com/favicon.ico"
			got := GetFaviconBase64(context.Background(), faviconURL, fetchFn)
			if len(calledWith) != 1 || calledWith[0] != faviconURL {
				t.Fatalf("fetch calls = %v, want [%s]", calledWith, faviconURL)
			}
			if tc.wantAbsent {
				if got != nil {
					t.Fatalf("GetFaviconBase64 = %v, want nil", *got)
				}
				return
			}
			if got == nil || *got != tc.want {
				t.Fatalf("GetFaviconBase64 = %v, want %q", got, tc.want)
			}
		})
	}
}

func TestFetchFaviconCases(t *testing.T) {
	iconData := "icon data"
	expectedBase64 := base64.StdEncoding.EncodeToString([]byte(iconData))

	homepageWithIcon := `<html><head><link rel="icon" href="/favicon.ico"></head><body></body></html>`
	homepageWithoutIcon := `<html><head></head><body></body></html>`

	t.Run("returns data URI when favicon is found", func(t *testing.T) {
		var calledWith []string
		fetchFn := func(ctx context.Context, rawURL string) (*http.Response, error) {
			calledWith = append(calledWith, rawURL)
			if len(calledWith) == 1 {
				return makeResponse(200, homepageWithIcon, "text/html"), nil
			}
			return makeResponse(200, iconData, "image/png"), nil
		}
		got := FetchFavicon(context.Background(), mustParseURL(t, "https://example.com"), fetchFn)
		if got == nil || *got != "data:image/png;base64,"+expectedBase64 {
			t.Fatalf("FetchFavicon = %v", got)
		}
		if len(calledWith) != 2 || calledWith[0] != "https://example.com" || calledWith[1] != "https://example.com/favicon.ico" {
			t.Fatalf("fetch calls = %v", calledWith)
		}
	})

	t.Run("returns nil when favicon is not found", func(t *testing.T) {
		var calledWith []string
		fetchFn := func(ctx context.Context, rawURL string) (*http.Response, error) {
			calledWith = append(calledWith, rawURL)
			return makeResponse(200, homepageWithoutIcon, "text/html"), nil
		}
		got := FetchFavicon(context.Background(), mustParseURL(t, "https://example.com"), fetchFn)
		if got != nil {
			t.Fatalf("FetchFavicon = %v, want nil", *got)
		}
		if len(calledWith) != 1 || calledWith[0] != "https://example.com" {
			t.Fatalf("fetch calls = %v", calledWith)
		}
	})
}
