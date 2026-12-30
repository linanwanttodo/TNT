// 搜索端点 URL 守卫：解析 TNT_WEB_SEARCH_URL 并强制主机白名单。
//
// 来源：core/util/urlGuard.ts
//
// TS 里 urlGuard 还从 publicHttpUrl 转导出 assertConfiguredHttpUrl /
// assertPublicHttpUrl / fetchConfiguredUrl / fetchPublicUrl；Go 不能转导出，
// 那些函数由同包 public_http_url.go（02.3）直接提供。
package util

import (
	"fmt"
	"net/url"
	"os"
	"strings"
)

// defaultSearchHosts 是 TNT_WEB_SEARCH_HOSTS 未设置时允许的搜索主机。
var defaultSearchHosts = []string{
	"lite.duckduckgo.com",
	"api.duckduckgo.com",
	"api.search.brave.com",
	"api.tavily.com",
	"google.serper.dev",
}

// HasConfiguredSearchEndpoint 报告是否配置了 JSON 搜索端点。
func HasConfiguredSearchEndpoint() bool {
	raw := os.Getenv("TNT_WEB_SEARCH_URL")
	return strings.TrimSpace(raw) != ""
}

// ResolveConfiguredSearchEndpoint 解析环境变量配置的搜索端点。
// 主机必须在白名单内（TNT_WEB_SEARCH_HOSTS 覆盖默认列表），解析结果按显式
// 受信任主机放行，因此自托管的 loopback 端点可用而未配置的主机不可达。
func ResolveConfiguredSearchEndpoint() (*url.URL, error) {
	raw := os.Getenv("TNT_WEB_SEARCH_URL")
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("TNT_WEB_SEARCH_URL is not configured")
	}
	parsed, err := url.Parse(raw)
	if err != nil || !parsed.IsAbs() || parsed.Host == "" {
		return nil, fmt.Errorf("Invalid URL: %s", raw)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("Blocked non-HTTP(S) URL: %s:", parsed.Scheme)
	}
	host := strings.ToLower(strings.Trim(parsed.Hostname(), "[]"))

	allowlistRaw := os.Getenv("TNT_WEB_SEARCH_HOSTS")
	if allowlistRaw == "" {
		allowlistRaw = strings.Join(defaultSearchHosts, ",")
	}
	allowed := false
	for _, entry := range strings.Split(allowlistRaw, ",") {
		if strings.EqualFold(strings.TrimSpace(entry), host) {
			allowed = true
			break
		}
	}
	if !allowed {
		return nil, fmt.Errorf("Blocked search host not on the allowlist: %s", host)
	}
	// 白名单是闸门：只有允许的主机才进入完整守卫，并按显式受信任主机放行。
	return AssertPublicHTTPURL(raw, PublicURLOptions{AllowedHosts: []string{host}})
}
