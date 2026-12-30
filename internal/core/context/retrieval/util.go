// 检索共用小工具：按文件路径与起止行去重 chunk。
//
// 来源：core/context/retrieval/util.ts
package retrieval

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DeduplicateChunks 保序去重：filepath + startLine + endLine 相同视为重复。
func DeduplicateChunks(chunks []core.Chunk) []core.Chunk {
	return util.DeduplicateArray(chunks, func(a, b core.Chunk) bool {
		return a.Filepath == b.Filepath && a.StartLine == b.StartLine && a.EndLine == b.EndLine
	})
}
