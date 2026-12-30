// 压缩后旧工具结果可保留的字符上限：按工具类别的窗口占比收紧，
// 默认绝对上限保持 DEFAULT_TOOL_RESULT_EXCERPT_CHARS。
//
// 来源：core/compaction/resultExcerptBudget.ts
package compaction

import (
	"math"

	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// CompactedResultExcerptCharsForTool 返回某工具旧结果压缩后的字符上限；窗口无效时返回 nil。
func CompactedResultExcerptCharsForTool(toolName string, contextWindow *float64) *int {
	if contextWindow == nil || math.IsNaN(*contextWindow) || math.IsInf(*contextWindow, 0) || *contextWindow <= 0 {
		return nil
	}
	budget := ResultBudgetForTool(toolName, *contextWindow, nil)
	limit := max(1, min(coreutil.DefaultToolResultExcerptChars, budget))
	return &limit
}
