// 压缩后旧结果摘录字符上限测试：宽窗口保持旧上限，小窗口按类别收紧，无效窗口返回 nil。
// 来源：extensions/cli/src/compaction/resultExcerptBudget.test.ts
package compaction_test

import (
	"math"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/compaction"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

func TestCompactedResultExcerptCharsForTool(t *testing.T) {
	window := func(v float64) *float64 { return &v }

	t.Run("keeps the existing ceiling on a wide window", func(t *testing.T) {
		for _, tool := range []string{"Read", "Search", "Bash"} {
			got := compaction.CompactedResultExcerptCharsForTool(tool, window(200_000))
			if got == nil || *got != coreutil.DefaultToolResultExcerptChars {
				t.Errorf("%s = %v, want %d", tool, got, coreutil.DefaultToolResultExcerptChars)
			}
		}
	})
	t.Run("trims old excerpts by class on a small window", func(t *testing.T) {
		read := compaction.CompactedResultExcerptCharsForTool("Read", window(8_000))
		bash := compaction.CompactedResultExcerptCharsForTool("Bash", window(8_000))
		search := compaction.CompactedResultExcerptCharsForTool("Search", window(8_000))
		other := compaction.CompactedResultExcerptCharsForTool("Todo", window(8_000))
		if read == nil || *read != 1_600 || bash == nil || *bash != 960 || search == nil || *search != 800 || other == nil || *other != 640 {
			t.Fatalf("got read=%v bash=%v search=%v other=%v", read, bash, search, other)
		}
		if !(*read > *bash && *bash > *search) {
			t.Fatalf("ordering broken: read=%d bash=%d search=%d", *read, *bash, *search)
		}
	})
	t.Run("leaves the core default in charge without a usable window", func(t *testing.T) {
		if got := compaction.CompactedResultExcerptCharsForTool("Read", nil); got != nil {
			t.Errorf("nil window = %d", *got)
		}
		for _, w := range []float64{0, -1, math.NaN()} {
			if got := compaction.CompactedResultExcerptCharsForTool("Read", window(w)); got != nil {
				t.Errorf("window %v = %d, want nil", w, *got)
			}
		}
	})
	t.Run("never returns a zero budget for a tiny window", func(t *testing.T) {
		got := compaction.CompactedResultExcerptCharsForTool("Read", window(1))
		if got == nil || *got != 1 {
			t.Errorf("tiny window = %v, want 1", got)
		}
	})
}
