// URL 解析与 data URL 拆分工具。
//
// 来源：core/util/url.ts（parseDataUrl / extractBase64FromDataUrl 来自
// packages/openai-adapters/src/util/url.ts，原版由 url.ts 再导出）。
package util

import (
	"net/url"
	"strings"
)

// ParsedDataURL 是拆分后的 data URL。
type ParsedDataURL struct {
	MimeType   string `json:"mimeType"`
	Base64Data string `json:"base64Data"`
}

// CanParseURL 判断字符串能否被解析为绝对 URL（对应 URL.canParse）。
func CanParseURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	// 与 WHATWG new URL 一致：必须是带 scheme 的绝对 URL。
	return parsed.Scheme != ""
}

// ParseDataURL 以第一个逗号拆分 data URL；不含逗号时返回 nil。
func ParseDataURL(dataURL string) *ParsedDataURL {
	urlParts := strings.SplitN(dataURL, ",", 2)
	if len(urlParts) < 2 {
		return nil
	}
	return &ParsedDataURL{MimeType: urlParts[0], Base64Data: urlParts[1]}
}

// ExtractBase64FromDataURL 返回 data URL 的负载部分；格式不对返回空串。
func ExtractBase64FromDataURL(dataURL string) (string, bool) {
	parsed := ParseDataURL(dataURL)
	if parsed == nil {
		return "", false
	}
	return parsed.Base64Data, true
}
