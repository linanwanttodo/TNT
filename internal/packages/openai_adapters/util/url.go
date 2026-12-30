// 文件说明：解析 data URL（mimeType 与 base64 数据分离）。
// 来源：packages/openai-adapters/src/util/url.ts
package util

import "strings"

// ParsedDataURL 是 parseDataUrl 的返回结构。
type ParsedDataURL struct {
	MimeType   string
	Base64Data string
}

// ParseDataURL 按第一个逗号拆分 data URL；少于两段视为非法返回 nil。
func ParseDataURL(dataURL string) *ParsedDataURL {
	urlParts := strings.Split(dataURL, ",")
	if len(urlParts) < 2 {
		return nil
	}
	return &ParsedDataURL{
		MimeType:   urlParts[0],
		Base64Data: strings.Join(urlParts[1:], ","),
	}
}

// ExtractBase64FromDataURL 返回 data URL 中逗号之后的 base64 数据；非法返回 nil。
func ExtractBase64FromDataURL(dataURL string) *string {
	parsed := ParseDataURL(dataURL)
	if parsed == nil {
		return nil
	}
	data := parsed.Base64Data
	return &data
}
