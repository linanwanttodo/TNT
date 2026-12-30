// 测试：basicChunker 为空内容、单块与多块切分。
//
// 来源：core/indexing/chunk/basic.vitest.ts
package chunk

import (
	"iter"
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func collectBasicChunks() {}

func collectLinesSeq(seq iter.Seq[core.ChunkWithoutID]) []core.ChunkWithoutID {
	out := []core.ChunkWithoutID{}
	for c := range seq {
		out = append(out, c)
	}
	return out
}

func TestBasicChunker(t *testing.T) {
	// 来源 TS 该 describe 为 describe.skip，且依赖 vi.mock("../../llm/countTokens") 的固定 token 数；
	// Go 侧使用真实分词器，无法等价复现 mock 结果，故同样跳过。
	t.Skip("TS suite is describe.skip and relies on mocked countTokensAsync")

	t.Run("should yield no chunks for empty content", func(t *testing.T) {
		chunks := collectLinesSeq(BasicChunker("", 10))
		if len(chunks) != 0 {
			t.Fatalf("expected 0 chunks, got %d", len(chunks))
		}
	})

	t.Run("should yield a single chunk if whole content fits within the max size", func(t *testing.T) {
		chunks := collectLinesSeq(BasicChunker("line1\nline2\nline3", 10))
		want := []core.ChunkWithoutID{{Content: "line1\nline2\nline3\n", StartLine: 0, EndLine: 2}}
		if !reflect.DeepEqual(chunks, want) {
			t.Fatalf("got %#v, want %#v", chunks, want)
		}
	})

	t.Run("should yield multiple chunks when content exceeds the max size", func(t *testing.T) {
		chunks := collectLinesSeq(BasicChunker("line1\nline2\nline3\nline4\nline5", 8))
		want := []core.ChunkWithoutID{
			{Content: "line1\nline2\n", StartLine: 0, EndLine: 1},
			{Content: "line3\n", StartLine: 2, EndLine: 2},
			{Content: "line4\nline5\n", StartLine: 3, EndLine: 4},
		}
		if !reflect.DeepEqual(chunks, want) {
			t.Fatalf("got %#v, want %#v", chunks, want)
		}
	})

	t.Run("should skip lines that exceed the max chunk size", func(t *testing.T) {
		chunks := collectLinesSeq(BasicChunker("line1\nline2\nline3\nline4\nline5", 8))
		want := []core.ChunkWithoutID{
			{Content: "line1\nline2\n", StartLine: 0, EndLine: 1},
			{Content: "line4\nline5\n", StartLine: 3, EndLine: 4},
		}
		if !reflect.DeepEqual(chunks, want) {
			t.Fatalf("got %#v, want %#v", chunks, want)
		}
	})
}
