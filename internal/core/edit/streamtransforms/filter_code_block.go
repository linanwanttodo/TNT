// 代码块行过滤入口：实现唯一存放在 core/utils/streamTransforms，这里保留路径供既有 import 使用。
//
// 来源：core/edit/streamTransforms/filterCodeBlock.ts
package streamtransforms

import (
	"iter"

	coreutils "github.com/linanwanttodo/TNT/internal/core/utils/streamtransforms"
)

// FilterCodeBlockLines 转发到 utils/streamtransforms 的唯一实现。
func FilterCodeBlockLines(rawLines iter.Seq[string], filepath string) iter.Seq[string] {
	return coreutils.FilterCodeBlockLines(rawLines, filepath)
}
