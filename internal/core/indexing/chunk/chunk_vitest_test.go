// 测试：chunkDocument / chunkDocumentWithoutId / shouldChunk。
//
// 来源：core/indexing/chunk/chunk.vitest.ts
package chunk

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestShouldChunk(t *testing.T) {
	cases := []struct {
		name     string
		filePath string
		content  string
		want     bool
	}{
		{"chunks typescript file", "directory/file.ts", strings.Repeat("a", 10000), true},
		{"skips large file", "directory/file.ts", strings.Repeat("a", 1500000), false},
		{"skips empty file", "directory/file.ts", "", false},
		{"skips file without extension", "directory/with.dot/filename", strings.Repeat("a", 10000), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ShouldChunk(tc.filePath, tc.content); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestChunkDocument(t *testing.T) {
	t.Run("multiple chunks for large content", func(t *testing.T) {
		contents := strings.Join([]string{"short line", "another line", "third line"}, "\n")
		chunks := []core.Chunk{}
		for chunk := range ChunkDocument(context.Background(), ChunkDocumentParam{
			Filepath: "/test/file.txt", Contents: contents, MaxChunkSize: 10, Digest: "test-digest",
		}) {
			chunks = append(chunks, chunk)
		}
		for _, chunk := range chunks {
			if len(chunk.Content) == 0 {
				t.Fatalf("expected non-empty chunk content")
			}
		}
		if len(chunks) == 0 {
			t.Fatal("expected at least one chunk")
		}
	})

	t.Run("filters out chunks exceeding token limit", func(t *testing.T) {
		contents := "This is a much longer line with many words that will likely exceed the maxChunkSize token limit and should be filtered out by the chunkDocument function. This is a much longer line with many words that will likely exceed the maxChunkSize token limit and should be filtered out by the chunkDocument function."
		chunks := []core.Chunk{}
		for chunk := range ChunkDocument(context.Background(), ChunkDocumentParam{
			Filepath: "/test/large.txt", Contents: contents, MaxChunkSize: 10, Digest: "test-digest-2",
		}) {
			chunks = append(chunks, chunk)
		}
		for _, chunk := range chunks {
			if len(chunk.Content) != 0 {
				t.Fatalf("expected all chunks filtered out, got %q", chunk.Content)
			}
		}
	})
}

func TestChunkDocumentWithoutID(t *testing.T) {
	collect := func(uri, contents string, maxChunkSize int) []core.ChunkWithoutID {
		out := []core.ChunkWithoutID{}
		for chunk := range ChunkDocumentWithoutID(context.Background(), uri, contents, maxChunkSize) {
			out = append(out, chunk)
		}
		return out
	}

	t.Run("no chunks for empty content", func(t *testing.T) {
		if chunks := collect("file.txt", "", 100); len(chunks) != 0 {
			t.Fatalf("expected 0 chunks, got %d", len(chunks))
		}
	})

	t.Run("chunks text files", func(t *testing.T) {
		chunks := collect("file.txt", "Line 1\nLine 2\nLine 3", 100)
		if len(chunks) == 0 || !strings.Contains(chunks[0].Content, "Line 1") {
			t.Fatalf("unexpected chunks: %#v", chunks)
		}
	})

	t.Run("chunks code files", func(t *testing.T) {
		chunks := collect("file.js", "function test() {\n  return 42;\n}", 100)
		if len(chunks) == 0 || !strings.Contains(chunks[0].Content, "function test") {
			t.Fatalf("unexpected chunks: %#v", chunks)
		}
	})

	t.Run("chunks large content", func(t *testing.T) {
		contents := strings.Join(func() []string {
			lines := make([]string, 100)
			for i := range lines {
				lines[i] = "short line"
			}
			return lines
		}(), "\n")
		chunks := collect("file.txt", contents, 50)
		if len(chunks) <= 1 {
			t.Fatalf("expected multiple chunks, got %d", len(chunks))
		}
		for _, chunk := range chunks {
			if len(chunk.Content) == 0 {
				t.Fatalf("expected non-empty chunk content")
			}
		}
	})
}
