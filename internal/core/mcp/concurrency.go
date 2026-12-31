// MCP 服务器的调用并发策略：默认并行，显式 concurrency 配置优先；
// 已知带会话状态的服务器（浏览器类）在未配置时默认串行，避免并发调用互相踩状态。
package mcp

import "strings"

const (
	ConcurrencyParallel = "parallel"
	ConcurrencySerial   = "serial"
)

// knownStatefulServers 名字含这些片段的服务器默认串行；按子串匹配以覆盖厂商前缀和版本。
var knownStatefulServers = []string{
	"browser",
	"playwright",
	"puppeteer",
	"chrome",
	"chromium",
	"selenium",
}

// NormalizeConcurrency 校验并规范化 concurrency 取值；空串合法，表示未配置。
func NormalizeConcurrency(value string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "":
		return "", true
	case ConcurrencySerial:
		return ConcurrencySerial, true
	case ConcurrencyParallel:
		return ConcurrencyParallel, true
	}
	return "", false
}

// ServerIsSerial 报告某个服务器的工具调用是否必须串行。
func ServerIsSerial(name, concurrency string) bool {
	switch strings.ToLower(strings.TrimSpace(concurrency)) {
	case ConcurrencySerial:
		return true
	case ConcurrencyParallel:
		return false
	}
	lowerName := strings.ToLower(strings.TrimSpace(name))
	if lowerName == "" {
		return false
	}
	for _, known := range knownStatefulServers {
		if strings.Contains(lowerName, known) {
			return true
		}
	}
	return false
}

// EffectiveConcurrency 返回解析后的并发策略（serial 或 parallel）。
func EffectiveConcurrency(name, concurrency string) string {
	if ServerIsSerial(name, concurrency) {
		return ConcurrencySerial
	}
	return ConcurrencyParallel
}
