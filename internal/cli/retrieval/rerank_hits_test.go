// rerankHits 单测：无重排器/条数不符/报错时保持原顺序，正常时按分数稳定排序。
//
// 来源：extensions/cli/src/retrieval/rerankHits.test.ts
package retrieval_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/retrieval"
)

func rerankHit(filepath, content string, startLine int) retrieval.RetrievalHit {
	return retrieval.RetrievalHit{Filepath: filepath, Content: content, StartLine: startLine, EndLine: startLine}
}

var rerankSampleHits = []retrieval.RetrievalHit{
	rerankHit("/a.ts", "alpha", 1),
	rerankHit("/b.ts", "bravo", 2),
	rerankHit("/c.ts", "charlie", 3),
}

// fakeReranker 记录调用并返回预置分数或错误。
type fakeReranker struct {
	scores  []float64
	err     error
	calls   int
	queries []string
	chunks  [][]core.Chunk
}

func (f *fakeReranker) Rerank(_ context.Context, query string, chunks []core.Chunk) ([]float64, error) {
	f.calls++
	f.queries = append(f.queries, query)
	f.chunks = append(f.chunks, chunks)
	if f.err != nil {
		return nil, f.err
	}
	return f.scores, nil
}

func TestRerankHitsKeepsMergedOrderWhenNoRerankerConfigured(t *testing.T) {
	got := retrieval.RerankHits(context.Background(), nil, "query", rerankSampleHits)
	if &got[0] != &rerankSampleHits[0] {
		t.Fatal("no reranker must return the same slice")
	}
}

func TestRerankHitsReordersByScoreAndKeepsTiesInOriginalOrder(t *testing.T) {
	reranker := &fakeReranker{scores: []float64{0.1, 0.9, 0.9}}
	ordered := retrieval.RerankHits(context.Background(), reranker, "query", rerankSampleHits)
	paths := make([]string, 0, len(ordered))
	for _, entry := range ordered {
		paths = append(paths, entry.Filepath)
	}
	if got := strings.Join(paths, ","); got != "/b.ts,/c.ts,/a.ts" {
		t.Fatalf("ordered paths = %q", got)
	}
}

func TestRerankHitsPassesHitTextAndLocationToReranker(t *testing.T) {
	reranker := &fakeReranker{scores: []float64{1, 1, 1}}
	retrieval.RerankHits(context.Background(), reranker, "query", rerankSampleHits)
	if len(reranker.queries) != 1 || reranker.queries[0] != "query" {
		t.Fatalf("queries = %v", reranker.queries)
	}
	if len(reranker.chunks) != 1 || len(reranker.chunks[0]) != 3 {
		t.Fatalf("chunks = %v", reranker.chunks)
	}
	want := []struct {
		content, filepath         string
		startLine, endLine, index int
	}{
		{"alpha", "/a.ts", 1, 1, 0},
		{"bravo", "/b.ts", 2, 2, 1},
		{"charlie", "/c.ts", 3, 3, 2},
	}
	for i, expected := range want {
		chunk := reranker.chunks[0][i]
		if chunk.Content != expected.content || chunk.Filepath != expected.filepath ||
			chunk.StartLine != expected.startLine || chunk.EndLine != expected.endLine || chunk.Index != expected.index {
			t.Fatalf("chunk %d = %+v, want %+v", i, chunk, expected)
		}
	}
}

func TestRerankHitsKeepsOrderWhenRerankerReturnsWrongNumberOfScores(t *testing.T) {
	reranker := &fakeReranker{scores: []float64{1}}
	got := retrieval.RerankHits(context.Background(), reranker, "query", rerankSampleHits)
	if &got[0] != &rerankSampleHits[0] {
		t.Fatal("wrong score count must return the original slice")
	}
}

func TestRerankHitsKeepsOrderWhenRerankerThrows(t *testing.T) {
	reranker := &fakeReranker{err: errors.New("reranker down")}
	got := retrieval.RerankHits(context.Background(), reranker, "query", rerankSampleHits)
	if &got[0] != &rerankSampleHits[0] {
		t.Fatal("failing reranker must return the original slice")
	}
}

func TestRerankHitsDoesNotCallRerankerForSingleHit(t *testing.T) {
	reranker := &fakeReranker{scores: []float64{1}}
	retrieval.RerankHits(context.Background(), reranker, "query", rerankSampleHits[:1])
	if reranker.calls != 0 {
		t.Fatalf("calls = %d, want 0", reranker.calls)
	}
}
