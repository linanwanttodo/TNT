// 文档分块：优先代码结构分块，失败则退回基础分块，并按 token 上限过滤。
//
// 来源：core/indexing/chunk/chunk.ts
package chunk

import (
	"context"
	"iter"
	"strings"
	"unicode/utf16"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ChunkDocumentParam 是 ChunkDocument 的入参。
type ChunkDocumentParam struct {
	Filepath     string
	Contents     string
	MaxChunkSize int
	Digest       string
}

// 代码结构分块器在 code.go 的 init 中注册，避免两个文件间的初始化顺序依赖。
var codeChunkerHook func(ctx context.Context, fileUri, contents string, maxChunkSize int) iter.Seq[core.ChunkWithoutID]

// SetCodeChunkerHook 注册代码分块器。
func SetCodeChunkerHook(fn func(ctx context.Context, fileUri, contents string, maxChunkSize int) iter.Seq[core.ChunkWithoutID]) {
	codeChunkerHook = fn
}

// non-code extensions 虽然支持 tree-sitter 但没有代码结构，走基础分块。
var nonCodeExtensions = map[string]bool{
	"css": true, "html": true, "htm": true, "json": true, "toml": true, "yaml": true, "yml": true,
}

// ChunkDocumentWithoutID 产出不带文件元信息的分块。
func ChunkDocumentWithoutID(ctx context.Context, fileUri string, contents string, maxChunkSize int) iter.Seq[core.ChunkWithoutID] {
	return func(yield func(core.ChunkWithoutID) bool) {
		if strings.TrimSpace(contents) == "" {
			return
		}
		extension := util.GetURIFileExtension(fileUri)

		if _, ok := util.SupportedLanguages[extension]; ok && !nonCodeExtensions[extension] && codeChunkerHook != nil {
			for chunk := range codeChunkerHook(ctx, fileUri, contents, maxChunkSize) {
				if !yield(chunk) {
					return
				}
			}
			return
		}

		for chunk := range BasicChunker(contents, maxChunkSize) {
			if !yield(chunk) {
				return
			}
		}
	}
}

// ChunkDocument 产出带 digest / index / filepath 的分块，并过滤超限块。
func ChunkDocument(ctx context.Context, param ChunkDocumentParam) iter.Seq[core.Chunk] {
	return func(yield func(core.Chunk) bool) {
		index := 0
		for chunkWithoutID := range ChunkDocumentWithoutID(ctx, param.Filepath, param.Contents, param.MaxChunkSize) {
			if llm.CountTokens(chunkWithoutID.Content, "") > param.MaxChunkSize {
				continue
			}
			chunk := core.Chunk{
				ChunkWithoutID: chunkWithoutID,
				Digest:         param.Digest,
				Index:          index,
				Filepath:       param.Filepath,
			}
			index++
			if !yield(chunk) {
				return
			}
		}
	}
}

// ShouldChunk 判断文件是否值得分块：超过 1M 字符、空文件或无扩展名都不分块。
func ShouldChunk(fileUri string, contents string) bool {
	if utf16Len(contents) > 1000000 {
		return false
	}
	if len(contents) == 0 {
		return false
	}
	baseName := util.GetURIPathBasename(fileUri)
	return strings.Contains(baseName, ".")
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}
