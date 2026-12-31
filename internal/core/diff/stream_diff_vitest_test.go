// 流式差异测试（翻译自 core/diff/streamDiff.vitest.ts）。
//
// 来源：core/diff/streamDiff.vitest.ts
package diff

import (
	"iter"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/linanwanttodo/TNT/internal/core"
)

// oracleHunk 对应测试里 npm myers-diff 返回的 hunk 摘要。
type oracleHunk struct {
	add  int
	del  int
	kind string
}

func changedCount(count int) bool { return count > 0 }

func (h oracleHunk) diffType() string {
	if changedCount(h.add) && !changedCount(h.del) {
		return "new"
	}
	if !changedCount(h.add) && changedCount(h.del) {
		return "old"
	}
	if changedCount(h.add) && changedCount(h.del) {
		return "modification"
	}
	return ""
}

// oracleMyersDiff 用独立 DP LCS 模拟 myers-diff，仅用于断言差异类型与数量。
func oracleMyersDiff(oldLines, newLines []string) []oracleHunk {
	n, m := len(oldLines), len(newLines)
	if n == 0 && m == 0 {
		return nil
	}
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if oldLines[i] == newLines[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	type op struct {
		del bool
	}
	var ops []op
	i, j := 0, 0
	for i < n && j < m {
		if oldLines[i] == newLines[j] {
			ops = append(ops, op{del: false})
			ops = append(ops, op{del: true}) // same marker folded below
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			ops = append(ops, op{del: true}) // delete
			i++
		} else {
			ops = append(ops, op{del: false}) // insert
			j++
		}
	}
	for i < n {
		ops = append(ops, op{del: true})
		i++
	}
	for j < m {
		ops = append(ops, op{del: false})
		j++
	}
	_ = ops
	// 直接按经典编辑脚本分组，same 之外的连续段为一个 hunk。
	var hunks []oracleHunk
	cur := oracleHunk{}
	flush := func() {
		if cur.add > 0 || cur.del > 0 {
			hunks = append(hunks, cur)
			cur = oracleHunk{}
		}
	}
	i, j = 0, 0
	for i < n && j < m {
		if oldLines[i] == newLines[j] {
			flush()
			i++
			j++
			continue
		}
		if dp[i+1][j] >= dp[i][j+1] {
			cur.del++
			i++
		} else {
			cur.add++
			j++
		}
	}
	for ; i < n; i++ {
		cur.del++
	}
	for ; j < m; j++ {
		cur.add++
	}
	flush()
	return hunks
}

var diffSymbols = map[string]string{"same": "", "new": "+", "old": "-"}

func displayDiff(diff []core.DiffLine) string {
	lines := make([]string, 0, len(diff))
	for _, d := range diff {
		lines = append(lines, diffSymbols[d.Type]+" "+d.Line)
	}
	return strings.Join(lines, "\n")
}

func expectFixtureDiff(t *testing.T, file string) {
	t.Helper()
	examplesRoot, err := filepath.Abs(filepath.Join("testdata", "test-examples"))
	if err != nil {
		t.Fatal(err)
	}
	testFilePath := filepath.Join(examplesRoot, file+".diff")
	rel, err := filepath.Rel(examplesRoot, testFilePath)
	if err != nil || strings.HasPrefix(rel, "..") {
		t.Fatalf("Fixture path escapes the test-examples root: %s", file)
	}
	raw, err := os.ReadFile(testFilePath)
	if err != nil {
		t.Fatal(err)
	}
	// Windows 检出可能把夹具转成 CRLF，这里先统一换行再按分隔符拆分。
	normalized := strings.ReplaceAll(string(raw), "\r\n", "\n")
	parts := strings.Split(normalized, "\n---\n")
	cleaned := make([]string, len(parts))
	for i, part := range parts {
		part = strings.TrimLeft(part, "\n")
		cleaned[i] = strings.TrimRightFunc(part, unicode.IsSpace)
	}
	if len(cleaned) < 3 {
		t.Fatalf("bad fixture %s", file)
	}
	oldText, newText, expectedDiff := cleaned[0], cleaned[1], cleaned[2]
	oldLines := strings.Split(oldText, "\n")
	newLines := strings.Split(newText, "\n")
	streamDiffs := collectDiffLines(StreamDiff(oldLines, GenerateLines(newLines)))
	displayed := displayDiff(streamDiffs)
	if strings.TrimSpace(expectedDiff) == "" {
		t.Fatalf("Expected diff is empty in %s", testFilePath)
	}
	if displayed != expectedDiff {
		t.Fatalf("diff mismatch for %s:\n--- got ---\n%s\n--- want ---\n%s", file, displayed, expectedDiff)
	}
}

func collectDiffLines(seq iter.Seq[core.DiffLine]) []core.DiffLine {
	var out []core.DiffLine
	for line := range seq {
		out = append(out, line)
	}
	return out
}

func collectDiffs(oldLines, newLines []string) ([]core.DiffLine, []oracleHunk) {
	streamDiffs := collectDiffLines(StreamDiff(oldLines, GenerateLines(newLines)))
	return streamDiffs, oracleMyersDiff(oldLines, newLines)
}

func assertDiff(t *testing.T, got, want []core.DiffLine) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d\ngot %#v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Type != want[i].Type || got[i].Line != want[i].Line {
			t.Fatalf("at %d: got %#v want %#v", i, got[i], want[i])
		}
	}
}

func dl(typ, line string) core.DiffLine {
	return core.DiffLine{DiffObject: core.DiffObject{Type: typ}, Line: line}
}

func TestStreamDiff(t *testing.T) {
	t.Run("no changes", func(t *testing.T) {
		oldLines := []string{"first item", "second arg", "third param"}
		newLines := []string{"first item", "second arg", "third param"}
		streamDiffs, myersDiffs := collectDiffs(oldLines, newLines)
		assertDiff(t, streamDiffs, []core.DiffLine{
			dl("same", "first item"), dl("same", "second arg"), dl("same", "third param"),
		})
		if len(myersDiffs) != 0 {
			t.Fatalf("myersDiffs = %v", myersDiffs)
		}
	})

	t.Run("add new line", func(t *testing.T) {
		oldLines := []string{"first item", "second arg"}
		newLines := []string{"first item", "second arg", "third param"}
		streamDiffs, myersDiffs := collectDiffs(oldLines, newLines)
		assertDiff(t, streamDiffs, []core.DiffLine{
			dl("same", "first item"), dl("same", "second arg"), dl("new", "third param"),
		})
		if len(myersDiffs) != 1 || myersDiffs[0].diffType() != "new" {
			t.Fatalf("myersDiffs = %v", myersDiffs)
		}
	})

	t.Run("remove line", func(t *testing.T) {
		oldLines := []string{"first item", "second arg", "third param"}
		newLines := []string{"first item", "third param"}
		streamDiffs, myersDiffs := collectDiffs(oldLines, newLines)
		assertDiff(t, streamDiffs, []core.DiffLine{
			dl("same", "first item"), dl("old", "second arg"), dl("same", "third param"),
		})
		if len(myersDiffs) != 1 || myersDiffs[0].diffType() != "old" {
			t.Fatalf("myersDiffs = %v", myersDiffs)
		}
	})

	t.Run("modify line", func(t *testing.T) {
		oldLines := []string{"first item", "second arg", "third param"}
		newLines := []string{"first item", "modified second arg", "third param"}
		streamDiffs, myersDiffs := collectDiffs(oldLines, newLines)
		assertDiff(t, streamDiffs, []core.DiffLine{
			dl("same", "first item"), dl("old", "second arg"), dl("new", "modified second arg"), dl("same", "third param"),
		})
		if len(myersDiffs) != 1 || myersDiffs[0].diffType() != "modification" {
			t.Fatalf("myersDiffs = %v", myersDiffs)
		}
	})

	t.Run("add multiple lines", func(t *testing.T) {
		oldLines := []string{"first item", "fourth val"}
		newLines := []string{"first item", "second arg", "third param", "fourth val"}
		streamDiffs, myersDiffs := collectDiffs(oldLines, newLines)
		assertDiff(t, streamDiffs, []core.DiffLine{
			dl("same", "first item"), dl("new", "second arg"), dl("new", "third param"), dl("same", "fourth val"),
		})
		if len(myersDiffs) == 0 || myersDiffs[0].add != 2 || myersDiffs[0].diffType() != "new" {
			t.Fatalf("myersDiffs = %v", myersDiffs)
		}
	})

	t.Run("remove multiple lines", func(t *testing.T) {
		oldLines := []string{"first item", "second arg", "third param", "fourth val"}
		newLines := []string{"first item", "fourth val"}
		streamDiffs, myersDiffs := collectDiffs(oldLines, newLines)
		assertDiff(t, streamDiffs, []core.DiffLine{
			dl("same", "first item"), dl("old", "second arg"), dl("old", "third param"), dl("same", "fourth val"),
		})
		if len(myersDiffs) == 0 || myersDiffs[0].del != 2 || myersDiffs[0].diffType() != "old" {
			t.Fatalf("myersDiffs = %v", myersDiffs)
		}
	})

	t.Run("empty old lines", func(t *testing.T) {
		var oldLines []string
		newLines := []string{"first item", "second arg"}
		streamDiffs, myersDiffs := collectDiffs(oldLines, newLines)
		assertDiff(t, streamDiffs, []core.DiffLine{dl("new", "first item"), dl("new", "second arg")})
		if len(myersDiffs) == 0 || myersDiffs[0].add != 2 || myersDiffs[0].diffType() != "new" {
			t.Fatalf("myersDiffs = %v", myersDiffs)
		}
	})

	t.Run("empty new lines", func(t *testing.T) {
		oldLines := []string{"first item", "second arg"}
		var newLines []string
		streamDiffs, myersDiffs := collectDiffs(oldLines, newLines)
		assertDiff(t, streamDiffs, []core.DiffLine{dl("old", "first item"), dl("old", "second arg")})
		if len(myersDiffs) == 0 || myersDiffs[0].del != 2 || myersDiffs[0].diffType() != "old" {
			t.Fatalf("myersDiffs = %v", myersDiffs)
		}
	})

	t.Run("tabs vs. spaces differences are ignored", func(t *testing.T) {
		expectFixtureDiff(t, "fastapi-tabs-vs-spaces.py")
	})

	t.Run("trailing whitespaces should match", func(t *testing.T) {
		oldLines := []string{"first item  ", "second arg ", "third param  "}
		newLines := []string{"first item", "second arg", "third param "}
		streamDiffs, _ := collectDiffs(oldLines, newLines)
		assertDiff(t, streamDiffs, []core.DiffLine{
			dl("same", "first item  "), dl("same", "second arg "), dl("same", "third param  "),
		})
	})

	for _, trailingWhitespace := range []bool{false, true} {
		trailingWhitespace := trailingWhitespace
		name := "false"
		if trailingWhitespace {
			name = "true"
		}
		t.Run("ignores indentation changes for sufficiently long lines (trailingWhitespace: "+name+")", func(t *testing.T) {
			oldLines := []string{
				" short", "   middle", " a long enough line", "  short2", "indented line", "final line",
			}
			newLines := []string{
				"short", "middle", "a long enough line", "short2", " indented line", "final line",
			}
			if trailingWhitespace {
				for i := range oldLines {
					oldLines[i] += " "
				}
			}
			streamDiffs, _ := collectDiffs(oldLines, newLines)
			var expected []core.DiffLine
			if trailingWhitespace {
				expected = []core.DiffLine{
					dl("old", " short "), dl("new", "short"),
					dl("old", "   middle "), dl("new", "middle"),
					dl("same", " a long enough line "), dl("same", "  short2 "),
					dl("same", "indented line "), dl("same", "final line "),
				}
			} else {
				expected = []core.DiffLine{
					dl("old", " short"), dl("new", "short"),
					dl("old", "   middle"), dl("new", "middle"),
					dl("same", " a long enough line"), dl("same", "  short2"),
					dl("same", "indented line"), dl("same", "final line"),
				}
			}
			assertDiff(t, streamDiffs, expected)
		})
	}

	t.Run("preserves original lines for minor reindentation in simple block", func(t *testing.T) {
		oldLines := []string{"if (checkValueOf(x)) {", "   doSomethingWith(x);", "}"}
		newLines := []string{"if (checkValueOf(x)) {", "  doSomethingWith(x);", "}"}
		streamDiffs, _ := collectDiffs(oldLines, newLines)
		assertDiff(t, streamDiffs, []core.DiffLine{
			dl("same", "if (checkValueOf(x)) {"),
			dl("same", "   doSomethingWith(x);"),
			dl("same", "}"),
		})
	})

	t.Run("uses new lines for nested reindentation changes", func(t *testing.T) {
		oldLines := []string{"if (checkValueOf(x)) {", "   doSomethingWith(x);", "}"}
		newLines := []string{
			"if (checkValueOf(x)) {",
			"   if (reallyCheckValueOf(x)) {",
			"     doSomethingElseWith(x);",
			"   }",
			"}",
		}
		streamDiffs, _ := collectDiffs(oldLines, newLines)
		assertDiff(t, streamDiffs, []core.DiffLine{
			dl("same", "if (checkValueOf(x)) {"),
			dl("new", "   if (reallyCheckValueOf(x)) {"),
			dl("old", "   doSomethingWith(x);"),
			dl("new", "     doSomethingElseWith(x);"),
			dl("old", "}"),
			dl("new", "   }"),
			dl("new", "}"),
		})
	})

	t.Run("FastAPI example", func(t *testing.T) {
		expectFixtureDiff(t, "fastapi.py")
	})

	t.Run("FastAPI comments", func(t *testing.T) {
		expectFixtureDiff(t, "add-comments.py")
	})

	t.Run("Mock LLM example", func(t *testing.T) {
		expectFixtureDiff(t, "mock-llm.ts")
	})
}
