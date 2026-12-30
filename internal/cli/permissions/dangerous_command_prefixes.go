// CLI 权限包的再导出：危险 allow 前缀表与判定，实现在 internal/core/permissions。
// 保留 CLI 旧的导入路径；新代码应直接从 core 包导入。
// 来源：extensions/cli/src/permissions/dangerousCommandPrefixes.ts
package permissions

import coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"

// DangerousAllowPrefixes 是会让 allow 规则无法覆盖实际执行内容的前缀表。
var DangerousAllowPrefixes = coreperm.DangerousAllowPrefixes

// HasDangerousAllowPrefix 报告命令的任一段是否以能运行任意代码的程序开头。
func HasDangerousAllowPrefix(command any) bool {
	return coreperm.HasDangerousAllowPrefix(command)
}
