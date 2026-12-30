// 兼容路径：括号匹配服务实现统一放在 internal/core/util。
//
// 来源：core/autocomplete/filtering/BracketMatchingService.ts
package filtering

import "github.com/linanwanttodo/TNT/internal/core/util"

// BracketMatchingService 是 util.BracketMatchingService 的别名，保留旧的导入路径。
type BracketMatchingService = util.BracketMatchingService

// Brackets / BracketsReverse 是开闭括号映射的别名。
var (
	Brackets        = util.Brackets
	BracketsReverse = util.BracketsReverse
)
