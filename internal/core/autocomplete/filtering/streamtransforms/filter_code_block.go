// 兼容路径：代码块过滤实现统一放在 internal/core/utils/streamtransforms。
//
// 来源：core/autocomplete/filtering/streamTransforms/filterCodeBlock.ts
package streamtransforms

import (
	"iter"

	utstr "github.com/linanwanttodo/TNT/internal/core/utils/streamtransforms"
)

// FilterCodeBlockLines 过滤代码块行流；filepath 为空等价于 TS 未传文件路径。
func FilterCodeBlockLines(rawLines iter.Seq[string], filepath string) iter.Seq[string] {
	return utstr.FilterCodeBlockLines(rawLines, filepath)
}
