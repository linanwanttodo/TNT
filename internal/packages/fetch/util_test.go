// 代理环境变量、NO_PROXY 匹配与请求选项代理相关测试。
//
// 来源：packages/fetch/src/util.test.ts
package fetch

import (
	"os"
	"runtime"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/config_types"
)

func clearProxyEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy"} {
		orig, had := os.LookupEnv(key)
		os.Unsetenv(key)
		t.Cleanup(func() {
			if had {
				os.Setenv(key, orig)
			} else {
				os.Unsetenv(key)
			}
		})
	}
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func TestGetProxyFromEnv(t *testing.T) {
	clearProxyEnv(t)

	if p := GetProxyFromEnv("http:"); p != nil {
		t.Errorf("expected nil, got %v", *p)
	}
	if p := GetProxyFromEnv("https:"); p != nil {
		t.Errorf("expected nil, got %v", *p)
	}

	cases := []struct {
		name  string
		env   map[string]string
		proto string
		want  string
	}{
		{"HTTP_PROXY for http", map[string]string{"HTTP_PROXY": "http://proxy.example.com"}, "http:", "http://proxy.example.com"},
		{"lowercase http_proxy for http", map[string]string{"http_proxy": "http://proxy.example.com"}, "http:", "http://proxy.example.com"},
		{"HTTP_PROXY preferred over http_proxy", map[string]string{"HTTP_PROXY": "http://upper.example.com", "http_proxy": "http://lower.example.com"}, "http:", "http://upper.example.com"},
		{"HTTPS_PROXY for https", map[string]string{"HTTPS_PROXY": "https://secure.example.com"}, "https:", "https://secure.example.com"},
		{"lowercase https_proxy for https", map[string]string{"https_proxy": "https://secure.example.com"}, "https:", "https://secure.example.com"},
		{"falls back to HTTP_PROXY", map[string]string{"HTTP_PROXY": "http://fallback.example.com"}, "https:", "http://fallback.example.com"},
		{"HTTPS_PROXY preferred", map[string]string{
			"HTTPS_PROXY": "https://preferred.example.com",
			"https_proxy": "https://notused1.example.com",
			"HTTP_PROXY":  "http://notused2.example.com",
			"http_proxy":  "http://notused3.example.com",
		}, "https:", "https://preferred.example.com"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Windows 环境变量名大小写不敏感，HTTPS_PROXY 与 https_proxy 会相互覆盖，
			// 无法构造“大小写同时存在”的场景。
			if runtime.GOOS == "windows" && len(tc.env) > 1 {
				t.Skip("Windows 环境变量大小写不敏感，跳过同名变量优先级用例")
			}
			for _, k := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy"} {
				os.Unsetenv(k)
			}
			for k, v := range tc.env {
				os.Setenv(k, v)
			}
			got := derefString(GetProxyFromEnv(tc.proto))
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPatternMatchesHostname(t *testing.T) {
	cases := []struct {
		hostname, pattern string
		want              bool
	}{
		{"example.com", "example.com", true},
		{"example.com", "different.com", false},
		{"sub.example.com", "*.example.com", true},
		{"sub.sub.example.com", "*.example.com", true},
		{"example.com", "*.example.com", false},
		{"sub.different.com", "*.example.com", false},
		{"sub.example.com", ".example.com", true},
		{"example.com", ".example.com", true},
		{"different.com", ".example.com", false},
		{"EXAMPLE.com", "example.COM", true},
		{"sub.EXAMPLE.com", "*.example.COM", true},
		{"example.com:8080", "example.com:8080", true},
		{"example.com:8080", "example.com:9090", false},
		{"example.com", "example.com:8080", false},
		{"example.com:8080", "example.com", true},
		{"sub.example.com:8080", "*.example.com:8080", true},
		{"sub.example.com:9090", "*.example.com:8080", false},
		{"sub.example.com", "*.example.com:8080", false},
		{"sub.example.com:8080", ".example.com:8080", true},
		{"example.com:8080", ".example.com:8080", true},
		{"sub.example.com:9090", ".example.com:8080", false},
	}
	for _, tc := range cases {
		if got := PatternMatchesHostname(tc.hostname, tc.pattern); got != tc.want {
			t.Errorf("PatternMatchesHostname(%q, %q) = %v, want %v", tc.hostname, tc.pattern, got, tc.want)
		}
	}
}

func TestShouldBypassProxy(t *testing.T) {
	clearProxyEnv(t)

	if ShouldBypassProxy("example.com", nil) {
		t.Error("should be false when NO_PROXY unset")
	}

	os.Setenv("NO_PROXY", "example.com,another.com")
	if !ShouldBypassProxy("example.com", nil) {
		t.Error("expected exact match")
	}
	if ShouldBypassProxy("different.com", nil) {
		t.Error("unexpected match")
	}

	os.Setenv("NO_PROXY", "")
	if runtime.GOOS != "windows" {
		os.Setenv("no_proxy", "example.com")
	} else {
		os.Setenv("NO_PROXY", "example.com")
	}
	if !ShouldBypassProxy("example.com", nil) {
		t.Error("lowercase no_proxy not honored")
	}

	os.Setenv("NO_PROXY", "*.example.com")
	if runtime.GOOS != "windows" {
		os.Setenv("no_proxy", "")
	}
	if !ShouldBypassProxy("sub.example.com", nil) || ShouldBypassProxy("example.com", nil) || ShouldBypassProxy("different.com", nil) {
		t.Error("wildcard matching failed")
	}

	os.Setenv("NO_PROXY", ".example.com")
	if !ShouldBypassProxy("sub.example.com", nil) || !ShouldBypassProxy("example.com", nil) || ShouldBypassProxy("different.com", nil) {
		t.Error("suffix matching failed")
	}

	os.Setenv("NO_PROXY", "internal.local,*.example.com,.test.com")
	if !ShouldBypassProxy("internal.local", nil) || !ShouldBypassProxy("sub.example.com", nil) ||
		!ShouldBypassProxy("sub.test.com", nil) || !ShouldBypassProxy("test.com", nil) || ShouldBypassProxy("example.org", nil) {
		t.Error("multiple pattern matching failed")
	}

	os.Setenv("NO_PROXY", " example.com , *.test.org ")
	if !ShouldBypassProxy("example.com", nil) || !ShouldBypassProxy("subdomain.test.org", nil) {
		t.Error("whitespace trimming failed")
	}

	os.Setenv("NO_PROXY", "example.com:8080,*.test.org:443,.internal.net:8443")
	if !ShouldBypassProxy("example.com:8080", nil) || ShouldBypassProxy("example.com:9090", nil) ||
		!ShouldBypassProxy("sub.test.org:443", nil) || !ShouldBypassProxy("sub.internal.net:8443", nil) ||
		!ShouldBypassProxy("internal.net:8443", nil) {
		t.Error("port matching failed")
	}

	options := &config_types.RequestOptions{NoProxy: []string{"example.com:8080", "*.internal.net"}}
	if !ShouldBypassProxy("example.com:8080", options) || ShouldBypassProxy("example.com", options) ||
		!ShouldBypassProxy("server.internal.net", options) {
		t.Error("noProxy options failed")
	}

	os.Setenv("NO_PROXY", "example.org,*.test.com")
	options = &config_types.RequestOptions{NoProxy: []string{"example.com:8080", "*.internal.net"}}
	if !ShouldBypassProxy("example.org", options) || !ShouldBypassProxy("sub.test.com", options) ||
		!ShouldBypassProxy("example.com:8080", options) || !ShouldBypassProxy("server.internal.net", options) ||
		ShouldBypassProxy("other.domain", options) {
		t.Error("combined env + options failed")
	}

	os.Setenv("NO_PROXY", "example.org")
	options = &config_types.RequestOptions{NoProxy: []string{}}
	if !ShouldBypassProxy("example.org", options) || ShouldBypassProxy("different.com", options) {
		t.Error("empty noProxy array failed")
	}
}
