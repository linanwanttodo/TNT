// mergeHits 单测：主列表优先、去重、封顶。
//
// 来源：extensions/cli/src/retrieval/mergeHits.test.ts
package retrieval_test

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/retrieval"
)

func hit(filepath string, startLine, endLine int) retrieval.RetrievalHit {
	return retrieval.RetrievalHit{
		Filepath:  filepath,
		StartLine: startLine,
		EndLine:   endLine,
		Content:   "content of " + filepath,
	}
}

func hitPaths(hits []retrieval.RetrievalHit) string {
	paths := make([]string, 0, len(hits))
	for _, entry := range hits {
		paths = append(paths, entry.Filepath)
	}
	return strings.Join(paths, ",")
}

func TestMergeHitsKeepsPrimaryOrderAndAppendsSecondary(t *testing.T) {
	merged := retrieval.MergeHits([]retrieval.RetrievalHit{hit("a.ts", 1, 2), hit("b.ts", 1, 2)}, []retrieval.RetrievalHit{hit("c.ts", 1, 2)}, 10)
	if got := hitPaths(merged); got != "a.ts,b.ts,c.ts" {
		t.Fatalf("merged paths = %q", got)
	}
}

func TestMergeHitsDropsSecondaryHitRepeatingPrimaryChunk(t *testing.T) {
	merged := retrieval.MergeHits(
		[]retrieval.RetrievalHit{hit("a.ts", 1, 5)},
		[]retrieval.RetrievalHit{hit("a.ts", 1, 5), hit("b.ts", 1, 2)},
		10,
	)
	if got := hitPaths(merged); got != "a.ts,b.ts" {
		t.Fatalf("merged paths = %q", got)
	}
}

func TestMergeHitsKeepsTwoRangesOfSameFileApart(t *testing.T) {
	merged := retrieval.MergeHits(
		[]retrieval.RetrievalHit{hit("a.ts", 1, 5)},
		[]retrieval.RetrievalHit{hit("a.ts", 6, 9)},
		10,
	)
	if len(merged) != 2 {
		t.Fatalf("merged length = %d, want 2", len(merged))
	}
}

func TestMergeHitsCapsCombinedList(t *testing.T) {
	merged := retrieval.MergeHits(
		[]retrieval.RetrievalHit{hit("a.ts", 1, 2), hit("b.ts", 1, 2)},
		[]retrieval.RetrievalHit{hit("c.ts", 1, 2), hit("d.ts", 1, 2)},
		3,
	)
	if got := hitPaths(merged); got != "a.ts,b.ts,c.ts" {
		t.Fatalf("merged paths = %q", got)
	}
}

func TestMergeHitsDoesNotExceedCapWhenPrimaryAlreadyLonger(t *testing.T) {
	merged := retrieval.MergeHits(
		[]retrieval.RetrievalHit{hit("a.ts", 1, 2), hit("b.ts", 1, 2), hit("c.ts", 1, 2)},
		nil,
		2,
	)
	if len(merged) != 2 {
		t.Fatalf("merged length = %d, want 2", len(merged))
	}
}
