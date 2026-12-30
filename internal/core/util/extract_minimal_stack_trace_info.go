// 从堆栈里提炼最小信息：只保留函数名，去掉绝对文件路径等敏感内容。
//
// 来源：core/util/extractMinimalStackTraceInfo.ts
package util

import (
	"regexp"
	"strings"
)

var stackPathPattern = regexp.MustCompile(`(?:[A-Za-z]:[\\/]|[\\/])[^\n]*?:\d+:\d+`)

// ExtractMinimalStackTraceInfo 提取堆栈中非 node_modules/node:internal 的函数名，
// 以 ", " 连接；输入不是字符串（或为空）时返回空串。
func ExtractMinimalStackTraceInfo(stack any) string {
	text, ok := stack.(string)
	if !ok {
		return ""
	}
	var parts []string
	for _, rawLine := range strings.Split(strings.TrimSpace(text), "\n") {
		line := strings.TrimSpace(rawLine)
		if !strings.HasPrefix(line, "at ") ||
			strings.Contains(line, "node_modules") ||
			strings.Contains(line, "node:internal") {
			continue
		}
		// 只取 " (" 之前的函数名部分；匿名函数行在这里被路径正则清空。
		name, _, _ := strings.Cut(line, " (")
		name = strings.Replace(name, "at ", "", 1)
		name = strings.TrimSpace(stackPathPattern.ReplaceAllString(name, ""))
		if name != "" {
			parts = append(parts, name)
		}
	}
	return strings.Join(parts, ", ")
}
