// 规划会话允许写入的文档扩展名判定。
//
// 来源：core/permissions/documentPath.ts
package permissions

import (
	"path/filepath"
	"strings"
)

// DocumentExtensions 是规划会话允许写入的扩展名，刻意保持狭窄。
var DocumentExtensions = []string{".md", ".mdx", ".markdown", ".rst", ".txt"}

// IsDocumentPath 判断路径是否指向文档文件；只看扩展名，未知扩展名一律拒绝。
func IsDocumentPath(filePath any) bool {
	text, ok := filePath.(string)
	if !ok {
		return false
	}
	extension := strings.ToLower(filepath.Ext(strings.TrimSpace(text)))
	if extension == "" {
		return false
	}
	for _, allowed := range DocumentExtensions {
		if extension == allowed {
			return true
		}
	}
	return false
}
