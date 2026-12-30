// 本文件提供代理环境变量、NO_PROXY 匹配与请求选项代理解析工具。
//
// 来源：packages/fetch/src/util.ts
package fetch

import (
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/packages/config_types"
)

func envFirst(keys ...string) *string {
	for _, key := range keys {
		if v := os.Getenv(key); v != "" {
			return &v
		}
	}
	return nil
}

// GetProxyFromEnv 读取协议对应的代理环境变量。
// https: 优先 HTTPS_PROXY/https_proxy，再回退 HTTP_PROXY/http_proxy；其他只看 HTTP_PROXY/http_proxy。
func GetProxyFromEnv(protocol string) *string {
	if protocol == "https:" {
		return envFirst("HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy")
	}
	return envFirst("HTTP_PROXY", "http_proxy")
}

// GetProxy 返回请求选项里的代理（优先）或环境变量里的代理。
func GetProxy(protocol string, requestOptions *config_types.RequestOptions) *string {
	if requestOptions != nil && requestOptions.Proxy != nil && *requestOptions.Proxy != "" {
		return requestOptions.Proxy
	}
	return GetProxyFromEnv(protocol)
}

// GetEnvNoProxyPatterns 读取 NO_PROXY/no_proxy 并转成小写、去空白的模式列表。
func GetEnvNoProxyPatterns() []string {
	envValue := os.Getenv("NO_PROXY")
	if envValue == "" {
		envValue = os.Getenv("no_proxy")
	}
	if envValue == "" {
		return []string{}
	}
	patterns := []string{}
	for _, item := range strings.Split(envValue, ",") {
		trimmed := strings.ToLower(strings.TrimSpace(item))
		if trimmed != "" {
			patterns = append(patterns, trimmed)
		}
	}
	return patterns
}

// GetReqOptionsNoProxyPatterns 把请求选项里的 noProxy 转成同样格式的模式列表。
func GetReqOptionsNoProxyPatterns(options *config_types.RequestOptions) []string {
	if options == nil || options.NoProxy == nil {
		return []string{}
	}
	patterns := []string{}
	for _, item := range options.NoProxy {
		trimmed := strings.ToLower(strings.TrimSpace(item))
		if trimmed != "" {
			patterns = append(patterns, trimmed)
		}
	}
	return patterns
}

// PatternMatchesHostname 判断主机名是否命中 NO_PROXY 模式：
// 支持精确匹配、*.example.com 通配、.example.com 后缀匹配，以及可选的 :port 限定。
func PatternMatchesHostname(hostname, pattern string) bool {
	hostParts := strings.Split(strings.ToLower(hostname), ":")
	hostnameWithoutPort := hostParts[0]
	hostnamePort := ""
	if len(hostParts) > 1 {
		hostnamePort = hostParts[1]
	}

	patternParts := strings.Split(strings.ToLower(pattern), ":")
	patternWithoutPort := patternParts[0]
	patternPort := ""
	if len(patternParts) > 1 {
		patternPort = patternParts[1]
	}

	if patternPort != "" && (hostnamePort == "" || hostnamePort != patternPort) {
		return false
	}

	if patternWithoutPort == hostnameWithoutPort {
		return true
	}
	// *.example.com 通配：只匹配子域名，不匹配裸域名
	if strings.HasPrefix(patternWithoutPort, "*.") &&
		strings.HasSuffix(hostnameWithoutPort, patternWithoutPort[1:]) {
		return true
	}
	// .example.com 后缀匹配：裸域名与子域名都匹配
	if strings.HasPrefix(patternWithoutPort, ".") &&
		strings.HasSuffix(hostnameWithoutPort, patternWithoutPort[1:]) {
		return true
	}

	return false
}

// ShouldBypassProxy 判断主机名是否应绕过代理（NO_PROXY 环境变量 + 请求选项 noProxy）。
func ShouldBypassProxy(hostname string, requestOptions *config_types.RequestOptions) bool {
	ignores := append(GetEnvNoProxyPatterns(), GetReqOptionsNoProxyPatterns(requestOptions)...)
	hostLowerCase := strings.ToLower(hostname)
	for _, ignore := range ignores {
		if PatternMatchesHostname(hostLowerCase, ignore) {
			return true
		}
	}
	return false
}
