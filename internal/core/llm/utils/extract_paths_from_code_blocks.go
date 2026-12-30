// 文件用途：从 Markdown 代码块 info string 中提取文件路径列表。
// 来源：core/llm/utils/extractPathsFromCodeBlocks.ts
package utils

import (
	"regexp"
	"strings"
)

var (
	codeBlockStartPattern = regexp.MustCompile("```[^\\n]+")
	codeBlockFilePattern  = regexp.MustCompile("([^\\s()```]+\\.[a-zA-Z0-9]+)")
	filenameExtPattern    = regexp.MustCompile(`\.[a-zA-Z0-9]+$`)
)

// ExtractPathsFromCodeBlocks 提取所有代码块块头里的文件路径并按首次出现去重。
func ExtractPathsFromCodeBlocks(content string) []string {
	paths := []string{}
	seen := map[string]struct{}{}

	for _, blockStart := range codeBlockStartPattern.FindAllString(content, -1) {
		match := codeBlockFilePattern.FindStringSubmatch(blockStart)
		if len(match) < 2 || match[1] == "" {
			continue
		}
		filename := match[1]
		if !filenameExtPattern.MatchString(filename) ||
			strings.Contains(filename, "://") {
			continue
		}
		if _, ok := seen[filename]; ok {
			continue
		}
		seen[filename] = struct{}{}
		paths = append(paths, filename)
	}
	return paths
}
