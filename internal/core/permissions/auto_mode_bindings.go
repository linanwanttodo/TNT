// CLI 绑定：使用 CLI 日志器调用核心 auto 模式分类器。
//
// 来源：core/permissions/autoModeBindings.ts
package permissions

import "github.com/linanwanttodo/TNT/internal/core/util"

type cliClassifierLogger struct{}

func (cliClassifierLogger) Warn(message string, meta ...any) {
	util.GetLogger().Warn(message, meta...)
}

// ClassifyAutoActionCLI 是 CLI 绑定入口：把核心分类器接到 CLI 日志器。
// 注：TS 里与核心导出同名，Go 同包内改用 CLI 后缀避免重名。
func ClassifyAutoActionCLI(ctx AutoClassifierContext) AutoClassifierVerdict {
	ctx.Logger = cliClassifierLogger{}
	return ClassifyAutoAction(ctx)
}
