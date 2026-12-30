// CLI 权限包的再导出：由配置决定的 git 调用识别，实现在 internal/core/permissions。
// 来源：extensions/cli/src/permissions/gitAlias.ts
package permissions

import coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"

// GitSegmentShape 描述一个 git 命令段的形状（子命令名与是否由配置决定）。
type GitSegmentShape = coreperm.GitSegmentShape

// GitSegmentShapeOf 返回一个命令段的 git 形状；不是 git 调用时返回 nil。
func GitSegmentShapeOf(segment string) *GitSegmentShape {
	return coreperm.ParseGitSegmentShape(segment)
}

// IsConfigDefinedGitSegment 报告命令段是否为效果由配置决定的 git 调用。
func IsConfigDefinedGitSegment(segment string) bool {
	return coreperm.IsConfigDefinedGitSegment(segment)
}
