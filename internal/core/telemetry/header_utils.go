// OTLP 请求头解析与终端类型检测。
//
// 来源：core/telemetry/headerUtils.ts
package telemetry

import (
	"os"
	"strings"
)

// ParseOtelHeaders 解析 "k=v,k2=v2" 形式的 OTLP 头。
func ParseOtelHeaders(headersStr string) map[string]string {
	headers := map[string]string{}
	if headersStr == "" {
		return headers
	}
	for _, header := range strings.Split(headersStr, ",") {
		parts := strings.Split(header, "=")
		if len(parts) < 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])
		if key != "" && value != "" {
			headers[key] = value
		}
	}
	return headers
}

// DetectTerminalType 返回终端类型；未知时返回空串（对应 TS 的 undefined）。
func DetectTerminalType() string {
	if value := os.Getenv("TERM_PROGRAM"); value != "" {
		return value
	}
	if os.Getenv("VSCODE_PID") != "" {
		return "vscode"
	}
	if os.Getenv("TMUX") != "" {
		return "tmux"
	}
	return ""
}
