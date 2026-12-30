// 链接白名单：只允许 http/https/mailto 协议渲染为可点击链接。
//
// 来源：core/util/safeLink.ts
package util

import (
	"net/url"
	"strings"
)

// AllowedLinkProtocols 是渲染链接允许的协议（command:/javascript: 不在其中）。
var AllowedLinkProtocols = []string{"http:", "https:", "mailto:"}

func hasControlChar(s string) bool {
	for _, r := range s {
		if r <= 0x1f || (r >= 0x7f && r <= 0x9f) {
			return true
		}
	}
	return false
}

// IsAllowedLinkURL 仅当 href 是字符串且使用允许协议时返回 true。
// 相对路径、无协议值与空值都返回 false，渲染方应按纯文本处理。
func IsAllowedLinkURL(href any) bool {
	s, ok := href.(string)
	if !ok {
		return false
	}
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return false
	}
	// 控制字符可能把协议藏过朴素的前缀检查。
	if hasControlChar(trimmed) {
		return false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return false
	}
	// 无 scheme 的相对地址不属于允许协议；Go 的 url.Parse 对 //host 也会给空 scheme。
	scheme := strings.ToLower(parsed.Scheme)
	if scheme == "" {
		return false
	}
	scheme += ":"
	for _, allowed := range AllowedLinkProtocols {
		if scheme == allowed {
			return true
		}
	}
	return false
}

// SafeLinkHref 返回可渲染的裁剪后 href；不允许时 ok 为 false。
func SafeLinkHref(href any) (string, bool) {
	if !IsAllowedLinkURL(href) {
		return "", false
	}
	return strings.TrimSpace(href.(string)), true
}
