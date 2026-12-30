// Git diff 缓存的兼容导出：共享实现位于 internal/core/diff。
// 来源：core/autocomplete/snippets/gitDiffCache.ts
package snippets

import "github.com/linanwanttodo/TNT/internal/core/diff"

// GitDiffCache 是进程内单例 diff 缓存。
type GitDiffCache = diff.GitDiffCache

// GitDiffCache 的导出函数别名（保持 TS 的导入路径语义）。
var (
	GetGitDiffCacheInstance   = diff.GetGitDiffCacheInstance
	GetDiffFnForIDE           = diff.GetDiffFnForIDE
	GetDiffsFromCache         = diff.GetDiffsFromCache
	ResetGitDiffCacheForTests = diff.ResetGitDiffCacheForTests
)
