// 文件用途：从 Markdown 代码块按文件路径提取块内容。
// 来源：core/llm/utils/extractContentFromCodeBlocks.ts
package utils

import (
	"regexp"
)

// ExtractContentFromCodeBlock 查找 info string 中含指定路径的代码块并返回其内容。
// 支持 ```lang path、```path 以及 ```lang path (1-10) 三种块头。
func ExtractContentFromCodeBlock(content string, path string) (string, bool) {
	escapedPath := regexp.QuoteMeta(path)
	pattern := regexp.MustCompile("(?s)```[^\\n]*\\b" + escapedPath + "(?:\\s+\\([\\d-]+\\))?[^\\n]*\\n(.*?)\\n```")
	match := pattern.FindStringSubmatch(content)
	if len(match) > 1 && match[1] != "" {
		return match[1], true
	}
	return "", false
}
