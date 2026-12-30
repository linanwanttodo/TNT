// 搜索端点守卫测试。
//
// 来源：core/util/urlGuard.vitest.ts
// 说明：原文件前半部分的 assertPublicHttpUrl / fetchPublicUrl 用例测的是
// publicHttpUrl.ts，对应测试归 02.3 的 public_http_url_vitest_test.go；
// 这里覆盖 urlGuard 自己导出的 hasConfiguredSearchEndpoint 与
// resolveConfiguredSearchEndpoint。
package util

import (
	"strings"
	"testing"
)

func TestResolveConfiguredSearchEndpoint(t *testing.T) {
	t.Run("fails when no endpoint is configured", func(t *testing.T) {
		t.Setenv("TNT_WEB_SEARCH_URL", "")
		if _, err := ResolveConfiguredSearchEndpoint(); err == nil || !strings.Contains(err.Error(), "not configured") {
			t.Fatalf("want not configured error, got %v", err)
		}
	})

	t.Run("rejects a private endpoint outside the allowlist", func(t *testing.T) {
		t.Setenv("TNT_WEB_SEARCH_URL", "http://127.0.0.1:8080/search")
		t.Setenv("TNT_WEB_SEARCH_HOSTS", "")
		if _, err := ResolveConfiguredSearchEndpoint(); err == nil || !strings.Contains(err.Error(), "allowlist") {
			t.Fatalf("want allowlist error, got %v", err)
		}
	})

	t.Run("allows a private endpoint the user explicitly allowlisted", func(t *testing.T) {
		t.Setenv("TNT_WEB_SEARCH_URL", "http://127.0.0.1:8080/search")
		t.Setenv("TNT_WEB_SEARCH_HOSTS", "127.0.0.1")
		endpoint, err := ResolveConfiguredSearchEndpoint()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if endpoint.Hostname() != "127.0.0.1" {
			t.Fatalf("want host 127.0.0.1, got %s", endpoint.Hostname())
		}
	})

	t.Run("rejects a public host that is not on the allowlist", func(t *testing.T) {
		t.Setenv("TNT_WEB_SEARCH_URL", "https://93.184.216.34/search")
		t.Setenv("TNT_WEB_SEARCH_HOSTS", "")
		if _, err := ResolveConfiguredSearchEndpoint(); err == nil || !strings.Contains(err.Error(), "allowlist") {
			t.Fatalf("want allowlist error, got %v", err)
		}
	})

	t.Run("rejects non-HTTP(S) protocols", func(t *testing.T) {
		t.Setenv("TNT_WEB_SEARCH_URL", "ftp://api.tavily.com/search")
		t.Setenv("TNT_WEB_SEARCH_HOSTS", "")
		if _, err := ResolveConfiguredSearchEndpoint(); err == nil || !strings.Contains(err.Error(), "non-HTTP") {
			t.Fatalf("want non-HTTP error, got %v", err)
		}
	})

	t.Run("rejects an invalid URL", func(t *testing.T) {
		t.Setenv("TNT_WEB_SEARCH_URL", "not a url")
		if _, err := ResolveConfiguredSearchEndpoint(); err == nil || !strings.Contains(err.Error(), "Invalid URL") {
			t.Fatalf("want Invalid URL error, got %v", err)
		}
	})
}

func TestHasConfiguredSearchEndpoint(t *testing.T) {
	t.Setenv("TNT_WEB_SEARCH_URL", "")
	if HasConfiguredSearchEndpoint() {
		t.Fatal("want false when unset")
	}
	t.Setenv("TNT_WEB_SEARCH_URL", "https://api.tavily.com/search")
	if !HasConfiguredSearchEndpoint() {
		t.Fatal("want true when configured")
	}
}
