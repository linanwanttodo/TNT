// CLI 权限包的再导出：只读 shell 命令识别，实现在 internal/core/permissions。
// 来源：extensions/cli/src/permissions/readOnlyCommand.ts
package permissions

import coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"

// IsReadOnlyCommand 报告命令是否可证明只读（无法证明一律按可写处理）。
func IsReadOnlyCommand(command any) bool {
	return coreperm.IsReadOnlyCommand(command)
}
