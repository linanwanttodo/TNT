// 全局常量与会话标题判定。
//
// 来源：core/util/constants.ts
package util

const (
	ExtensionName   = "tnt"
	NewSessionTitle = "New Session"
	// LegacyNewSessionTitle 是已移除的 Agent 窗口用过的标题，旧会话保留它。
	LegacyNewSessionTitle = "New Agent"
	GithubLink            = "https://github.com/linanwanttodo/TNT/issues/new/choose"
	DiscussionsLink       = "https://github.com/linanwanttodo/TNT/discussions"
)

// IsDefaultSessionTitle 报告标题是否仍为默认（新建/旧版）标题。
func IsDefaultSessionTitle(title string) bool {
	return title == NewSessionTitle || title == LegacyNewSessionTitle
}
