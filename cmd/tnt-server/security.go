// 文件说明：安全响应头与鉴权辅助，统一为所有 HTTP 响应添加基础防护头，
// 并提供 host-events WebSocket 的令牌校验。
package main

import (
	"net/http"
	"strings"
)

// securityHeaders 为所有响应添加基础安全头。
// HSTS 仅在 TLS（或反向代理声明 https）时下发，避免本地 HTTP 开发被浏览器强制升级。
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// hostEventsTokenValid 校验 host-events 连接使用的令牌：接受有效登录令牌或管理员令牌。
// 空令牌视为未鉴权（由调用方决定是否拒绝）。
func hostEventsTokenValid(token string) bool {
	token = strings.TrimSpace(token)
	if token == "" {
		return false
	}
	if _, ok := tokenEmail(token); ok {
		return true
	}
	return token == adminToken()
}
