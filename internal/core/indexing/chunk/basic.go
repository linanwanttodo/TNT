// 基础分块器：按行累计 token，把文本切成不超过上限的块。
//
// 来源：core/indexing/chunk/basic.ts
package chunk

import (
	"iter"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
)

// BasicChunker 逐行累计 token 并产出分块（token 计数与 TS countTokensAsync 使用同一默认分词器）。
func BasicChunker(contents string, maxChunkSize int) iter.Seq[core.ChunkWithoutID] {
	return func(yield func(core.ChunkWithoutID) bool) {
		if strings.TrimSpace(contents) == "" {
			return
		}

		chunkContent := ""
		chunkTokens := 0
		startLine := 0
		currLine := 0

		type lineToken struct {
			line       string
			tokenCount int
		}
		lines := strings.Split(contents, "\n")
		lineTokens := make([]lineToken, len(lines))
		for i, l := range lines {
			lineTokens[i] = lineToken{line: l, tokenCount: llm.CountTokens(l, "")}
		}

		for _, lt := range lineTokens {
			if chunkTokens+lt.tokenCount > maxChunkSize-5 {
				if !yield(core.ChunkWithoutID{Content: chunkContent, StartLine: startLine, EndLine: currLine - 1}) {
					return
				}
				chunkContent = ""
				chunkTokens = 0
				startLine = currLine
			}
			if lt.tokenCount < maxChunkSize {
				chunkContent += lt.line + "\n"
				chunkTokens += lt.tokenCount + 1
			}
			currLine++
		}

		yield(core.ChunkWithoutID{Content: chunkContent, StartLine: startLine, EndLine: currLine - 1})
	}
}
