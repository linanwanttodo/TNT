// 本文件：给 URL 路径补上缺失的尾斜杠与路径段（如 ollama 的 /v1/）。
// 来源：packages/openai-adapters/src/util/appendPathToUrl.ts
package util

import (
	"net/url"
	"strings"
)

// AppendPathToUrlIfNotPresent 在路径后面追加 pathWithoutSlash（带前后斜杠）；
// 已以该段结尾时不重复追加。URL 无法解析时返回原串。
func AppendPathToUrlIfNotPresent(urlString, pathWithoutSlash string) string {
	parsed, err := url.Parse(urlString)
	if err != nil {
		return urlString
	}
	if !strings.HasSuffix(parsed.Path, "/") {
		parsed.Path += "/"
	}
	if !strings.HasSuffix(parsed.Path, pathWithoutSlash+"/") {
		parsed.Path += pathWithoutSlash + "/"
	}
	return parsed.String()
}
