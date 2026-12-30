// serve 模式的请求令牌解析与恒定时间比较。
//
// 来源：extensions/cli/src/utils/requestToken.ts
package utils

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// TokenCookie 是 serve 会话令牌的 cookie 名。
const TokenCookie = "tnt_serve_token"

// RequestToken 取请求携带的令牌：优先 Authorization: Bearer，其次会话 cookie。
// ok=false 表示请求没有携带令牌（TS 的 undefined）。
func RequestToken(req *http.Request) (string, bool) {
	if header := req.Header.Get("Authorization"); strings.HasPrefix(header, "Bearer ") {
		return strings.TrimPrefix(header, "Bearer "), true
	}

	// Node 会把多条 Cookie 头用 "; " 拼成一条，这里保持同样的解析行为。
	cookies := strings.Join(req.Header.Values("Cookie"), "; ")
	if cookies == "" {
		return "", false
	}
	for _, segment := range strings.Split(cookies, ";") {
		at := strings.Index(segment, "=")
		if at == -1 || strings.TrimSpace(segment[:at]) != TokenCookie {
			continue
		}
		return strings.TrimSpace(segment[at+1:]), true
	}
	return "", false
}

// TokenEquals 恒定时间比较令牌；先比长度，避免泄露长度以外的内容。
func TokenEquals(presented, expected string) bool {
	presentedBytes := []byte(presented)
	expectedBytes := []byte(expected)
	return len(presentedBytes) == len(expectedBytes) &&
		subtle.ConstantTimeCompare(presentedBytes, expectedBytes) == 1
}
