// viewDiff 实现测试：未超限不截断、超限截断并附警告、多个 diff 合并。
// 来源：core/tools/implementations/viewDiff.vitest.ts
package implementations

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func stubDiffs(t *testing.T, diffs []string) {
	t.Helper()
	original := getDiffsFromCache
	getDiffsFromCache = func(context.Context, core.IDE) ([]string, error) {
		return diffs, nil
	}
	t.Cleanup(func() { getDiffsFromCache = original })
}

func TestViewDiffShouldNotTruncateDiffsUnderLineLimit(t *testing.T) {
	smallDiff := []string{
		"diff --git a/file1.txt b/file1.txt",
		"index 1234..5678 100644",
		"--- a/file1.txt",
		"+++ b/file1.txt",
		"@@ -1,3 +1,4 @@",
		" line1",
		"-line2",
		"+line2 modified",
		"+line3 added",
	}
	stubDiffs(t, smallDiff)

	result, err := ViewDiffImpl(context.Background(), nil, core.ToolExtras{IDE: &stubIDE{}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Fatalf("result length = %d, want 1 (no warning)", len(result))
	}
	if result[0].Name != "Diff" {
		t.Errorf("name = %q, want Diff", result[0].Name)
	}
	if result[0].Content != strings.Join(smallDiff, "\n") {
		t.Errorf("content = %q, want joined diff", result[0].Content)
	}
}

func TestViewDiffShouldTruncateDiffsExceedingLineLimit(t *testing.T) {
	largeDiffLines := make([]string, 0, DefaultGitDiffLineLimit+1000)
	for i := 0; i < DefaultGitDiffLineLimit+1000; i++ {
		largeDiffLines = append(largeDiffLines, "line content")
	}
	largeDiff := append([]string{
		"diff --git a/file1.txt b/file1.txt",
		"index 1234..5678 100644",
	}, largeDiffLines...)
	stubDiffs(t, []string{strings.Join(largeDiff, "\n")})

	result, err := ViewDiffImpl(context.Background(), nil, core.ToolExtras{IDE: &stubIDE{}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Fatalf("result length = %d, want 2 (diff + warning)", len(result))
	}
	resultLines := strings.Split(result[0].Content, "\n")
	if len(resultLines) != DefaultGitDiffLineLimit {
		t.Errorf("result lines = %d, want %d", len(resultLines), DefaultGitDiffLineLimit)
	}
	if result[1].Name != "Truncation warning" {
		t.Errorf("warning name = %q", result[1].Name)
	}
	if !strings.Contains(result[1].Content, "truncated") {
		t.Errorf("warning content missing truncated: %q", result[1].Content)
	}
	if !strings.Contains(result[1].Content, "5000 lines") {
		t.Errorf("warning content missing line limit: %q", result[1].Content)
	}
}

func TestViewDiffShouldHandleMultipleDiffsCorrectly(t *testing.T) {
	const lineLimit = 5000
	diff1 := strings.Join(repeatString("diff1 line", 3000), "\n")
	diff2 := strings.Join(repeatString("diff2 line", 3000), "\n")
	stubDiffs(t, []string{diff1, diff2})

	result, err := ViewDiffImpl(context.Background(), nil, core.ToolExtras{IDE: &stubIDE{}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Fatalf("result length = %d, want 2 (diff + warning)", len(result))
	}
	resultLines := strings.Split(result[0].Content, "\n")
	if len(resultLines) != lineLimit {
		t.Errorf("result lines = %d, want %d", len(resultLines), lineLimit)
	}
	if result[1].Name != "Truncation warning" {
		t.Errorf("warning name = %q, want Truncation warning", result[1].Name)
	}
}

func repeatString(value string, count int) []string {
	out := make([]string, count)
	for i := range out {
		out[i] = value
	}
	return out
}
