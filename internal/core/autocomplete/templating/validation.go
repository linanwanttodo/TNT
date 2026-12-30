// 补全片段有效性校验：过滤空片段、过期剪贴板与无关输出窗口。
// 来源：core/autocomplete/templating/validation.ts
package templating

import (
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/autocomplete/snippets"
)

const maxClipboardAge = 5 * 60 * 1000 // 5 分钟（毫秒）

func isValidClipboardSnippet(snippet snippets.AutocompleteSnippet) bool {
	copiedAt, err := time.Parse(time.RFC3339Nano, snippet.CopiedAt)
	if err != nil {
		// JS 的 new Date(invalid) 为 Invalid Date，比较结果为 false（视为不过期）。
		return true
	}
	isTooOld := time.Since(copiedAt).Milliseconds() > maxClipboardAge
	return !isTooOld
}

// IsValidSnippet 报告片段是否可用于提示词。
func IsValidSnippet(snippet snippets.AutocompleteSnippet) bool {
	if strings.TrimSpace(snippet.Content) == "" {
		return false
	}
	if snippet.Type == snippets.AutocompleteSnippetTypeClipboard {
		return isValidClipboardSnippet(snippet)
	}
	if strings.HasPrefix(snippet.Filepath, "output:extension-output-Continue.continue") {
		return false
	}
	return true
}
