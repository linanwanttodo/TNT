// 对应 core/context/retrieval/utils.vitest.ts：deduplicateChunks 按文件与行区间去重。
package retrieval

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func chunk(filepath string, start, end int, content string, index int) core.Chunk {
	return core.Chunk{
		ChunkWithoutID: core.ChunkWithoutID{
			Content:   content,
			StartLine: start,
			EndLine:   end,
		},
		Filepath: filepath,
		Digest:   "",
		Index:    index,
	}
}

func TestDeduplicateChunksEmpty(t *testing.T) {
	result := DeduplicateChunks([]core.Chunk{})
	if len(result) != 0 {
		t.Fatalf("expected empty slice, got %v", result)
	}
}

func TestDeduplicateChunksNoDuplicates(t *testing.T) {
	chunks := []core.Chunk{
		chunk("file1.ts", 0, 1, "chunk 1", 0),
		chunk("file2.ts", 2, 3, "chunk 2", 1),
	}
	result := DeduplicateChunks(chunks)
	if !reflect.DeepEqual(result, chunks) {
		t.Fatalf("expected %v, got %v", chunks, result)
	}
}

func TestDeduplicateChunksRemovesDuplicates(t *testing.T) {
	chunks := []core.Chunk{
		chunk("file1.ts", 0, 1, "chunk 1", 0),
		chunk("file1.ts", 0, 1, "chunk 1 duplicate", 0),
		chunk("file2.ts", 2, 3, "chunk 2", 1),
	}
	result := DeduplicateChunks(chunks)
	want := []core.Chunk{
		chunk("file1.ts", 0, 1, "chunk 1", 0),
		chunk("file2.ts", 2, 3, "chunk 2", 1),
	}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("expected %v, got %v", want, result)
	}
}

func TestDeduplicateChunksSameLinesDifferentContent(t *testing.T) {
	chunks := []core.Chunk{
		chunk("file1.ts", 0, 1, "chunk 1", 0),
		chunk("file1.ts", 0, 1, "chunk 1 different content", 0),
	}
	result := DeduplicateChunks(chunks)
	want := []core.Chunk{
		chunk("file1.ts", 0, 1, "chunk 1", 0),
	}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("expected %v, got %v", want, result)
	}
}
