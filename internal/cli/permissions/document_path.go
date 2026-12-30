// CLI 权限包的再导出：规划会话可写的文档扩展名判定，实现在 internal/core/permissions。
// 来源：extensions/cli/src/permissions/documentPath.ts
package permissions

import coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"

// DocumentExtensions 是规划模式允许写入的扩展名白名单。
var DocumentExtensions = coreperm.DocumentExtensions

// IsDocumentPath 报告路径是否指向文档文件（仅按扩展名判断）。
func IsDocumentPath(filePath any) bool {
	return coreperm.IsDocumentPath(filePath)
}
