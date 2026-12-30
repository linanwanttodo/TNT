// 压缩边界：标出旧回合被摘要替换的位置，只画一行分隔线，不打印摘要正文。
//
// 来源：extensions/cli/src/ui/components/CompactionBoundary.tsx
package components

import "github.com/linanwanttodo/TNT/internal/core/i18n"

// RenderCompactionBoundary 渲染压缩边界行。
//
// 摘要本身是模型上下文，所有界面都不把它打印进转录区；参考客户端画同样的
// 一行分隔线，把摘要打印出来会让压缩看起来像助手突然回了一份交接文档。
func RenderCompactionBoundary() string {
	theme := compDefaultTheme
	return compStyle("── ", "gray", "", false, false, false, false, true) +
		compStyle(i18n.T("compaction.boundary", nil), theme.Text.Subtle, "", false, false, false, false, true) +
		compStyle(" ──", "gray", "", false, false, false, false, true)
}
