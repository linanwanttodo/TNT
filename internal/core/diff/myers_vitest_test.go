// Myers 行/字符差异测试（翻译自 core/diff/myers.vitest.ts）。
//
// 来源：core/diff/myers.vitest.ts
package diff

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func intPtrForTest(v int) *int { return &v }

func diffLine(typ, line string) core.DiffLine {
	return core.DiffLine{DiffObject: core.DiffObject{Type: typ}, Line: line}
}

func equalDiffLines(t *testing.T, got, want []core.DiffLine) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d\ngot: %#v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Type != want[i].Type || got[i].Line != want[i].Line {
			t.Fatalf("at %d: got %#v, want %#v", i, got[i], want[i])
		}
	}
}

func TestMyersDiff(t *testing.T) {
	t.Run("should ...", func(t *testing.T) {
		linesA := util.Dedent("A\nB\nC\nD\nE")
		linesB := util.Dedent("A\nB\nC'\nD'\nE")
		got := MyersDiff(linesA, linesB)
		want := []core.DiffLine{
			diffLine("same", "A"),
			diffLine("same", "B"),
			diffLine("old", "C"),
			diffLine("old", "D"),
			diffLine("new", "C'"),
			diffLine("new", "D'"),
			diffLine("same", "E"),
		}
		equalDiffLines(t, got, want)
	})

	t.Run("should ignore newline differences at end", func(t *testing.T) {
		got := MyersDiff("A\nB\nC\n", "A\nB\nC")
		want := []core.DiffLine{
			diffLine("same", "A"),
			diffLine("same", "B"),
			diffLine("same", "C"),
		}
		equalDiffLines(t, got, want)
	})

	t.Run("should ignore single-line whitespace-only differences", func(t *testing.T) {
		got := MyersDiff("A\n    B\nC\n", "A\nB\nC")
		want := []core.DiffLine{
			diffLine("same", "A"),
			diffLine("same", "    B"),
			diffLine("same", "C"),
		}
		equalDiffLines(t, got, want)
	})
}

func sameChar(char string, oldIdx, newIdx, oldLine, newLine, oldChar, newChar int) core.DiffChar {
	return core.DiffChar{
		DiffObject:         core.DiffObject{Type: "same"},
		Char:               char,
		OldIndex:           intPtrForTest(oldIdx),
		NewIndex:           intPtrForTest(newIdx),
		OldCharIndexInLine: intPtrForTest(oldChar),
		NewCharIndexInLine: intPtrForTest(newChar),
		OldLineIndex:       intPtrForTest(oldLine),
		NewLineIndex:       intPtrForTest(newLine),
	}
}

func oldChar(char string, oldIdx, oldLine, oldChar int) core.DiffChar {
	return core.DiffChar{
		DiffObject:         core.DiffObject{Type: "old"},
		Char:               char,
		OldIndex:           intPtrForTest(oldIdx),
		OldCharIndexInLine: intPtrForTest(oldChar),
		OldLineIndex:       intPtrForTest(oldLine),
	}
}

func newChar(char string, newIdx, newLine, newChar int) core.DiffChar {
	return core.DiffChar{
		DiffObject:         core.DiffObject{Type: "new"},
		Char:               char,
		NewIndex:           intPtrForTest(newIdx),
		NewCharIndexInLine: intPtrForTest(newChar),
		NewLineIndex:       intPtrForTest(newLine),
	}
}

// compareDiffChars 按 JSON 语义比较（omitempty 指针字段等价）。
func compareDiffChars(t *testing.T, got, want []core.DiffChar) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d\ngot: %#v", len(got), len(want), got)
	}
	for i := range want {
		g, w := got[i], want[i]
		eqInt := func(a, b *int) bool {
			if a == nil || b == nil {
				return a == nil && b == nil
			}
			return *a == *b
		}
		if g.Type != w.Type || g.Char != w.Char ||
			!eqInt(g.OldIndex, w.OldIndex) || !eqInt(g.NewIndex, w.NewIndex) ||
			!eqInt(g.OldLineIndex, w.OldLineIndex) || !eqInt(g.NewLineIndex, w.NewLineIndex) ||
			!eqInt(g.OldCharIndexInLine, w.OldCharIndexInLine) || !eqInt(g.NewCharIndexInLine, w.NewCharIndexInLine) {
			t.Fatalf("at %d:\n got %#v\nwant %#v", i, g, w)
		}
	}
}

func TestMyersCharDiffSameLine(t *testing.T) {
	t.Run("should differentiate character changes", func(t *testing.T) {
		got := MyersCharDiff("hello world", "hello earth")
		want := []core.DiffChar{
			sameChar("hello ", 0, 0, 0, 0, 0, 0),
			oldChar("wo", 6, 0, 6),
			newChar("ea", 6, 0, 6),
			sameChar("r", 8, 8, 0, 0, 8, 8),
			oldChar("ld", 9, 0, 9),
			newChar("th", 9, 0, 9),
		}
		compareDiffChars(t, got, want)
	})

	t.Run("should handle insertions", func(t *testing.T) {
		got := MyersCharDiff("abc", "abxyzc")
		want := []core.DiffChar{
			sameChar("ab", 0, 0, 0, 0, 0, 0),
			newChar("xyz", 2, 0, 2),
			sameChar("c", 2, 5, 0, 0, 2, 5),
		}
		compareDiffChars(t, got, want)
	})

	t.Run("should handle deletions", func(t *testing.T) {
		got := MyersCharDiff("abxyzc", "abc")
		want := []core.DiffChar{
			sameChar("ab", 0, 0, 0, 0, 0, 0),
			oldChar("xyz", 2, 0, 2),
			sameChar("c", 5, 2, 0, 0, 5, 2),
		}
		compareDiffChars(t, got, want)
	})

	t.Run("should handle empty strings", func(t *testing.T) {
		got := MyersCharDiff("", "abc")
		want := []core.DiffChar{
			newChar("abc", 0, 0, 0),
		}
		compareDiffChars(t, got, want)
	})

	t.Run("should handle identical strings", func(t *testing.T) {
		got := MyersCharDiff("no changes here", "no changes here")
		want := []core.DiffChar{
			sameChar("no changes here", 0, 0, 0, 0, 0, 0),
		}
		compareDiffChars(t, got, want)
	})

	t.Run("should handle whitespace changes", func(t *testing.T) {
		got := MyersCharDiff("hello world", "hello  world")
		want := []core.DiffChar{
			sameChar("hello ", 0, 0, 0, 0, 0, 0),
			newChar(" ", 6, 0, 6),
			sameChar("world", 6, 7, 0, 0, 6, 7),
		}
		compareDiffChars(t, got, want)
	})

	t.Run("should handle complex changes", func(t *testing.T) {
		got := MyersCharDiff(
			"The quick brown fox jumps over the lazy dog",
			"The fast brown fox leaps over the sleeping dog",
		)
		want := []core.DiffChar{
			sameChar("The ", 0, 0, 0, 0, 0, 0),
			oldChar("quick", 4, 0, 4),
			newChar("fast", 4, 0, 4),
			sameChar(" brown fox ", 9, 8, 0, 0, 9, 8),
			oldChar("jum", 20, 0, 20),
			newChar("lea", 19, 0, 19),
			sameChar("ps over the ", 23, 22, 0, 0, 23, 22),
			newChar("s", 34, 0, 34),
			sameChar("l", 35, 35, 0, 0, 35, 35),
			oldChar("azy", 36, 0, 36),
			newChar("eeping", 36, 0, 36),
			sameChar(" dog", 39, 42, 0, 0, 39, 42),
		}
		compareDiffChars(t, got, want)
	})
}

func TestMyersCharDiffDifferentLines(t *testing.T) {
	t.Run("should track line indices for multi-line changes", func(t *testing.T) {
		oldContent := "Line one\nLine two\nLine three"
		newContent := "Line one\nModified line\nLine three"
		got := MyersCharDiff(oldContent, newContent)
		want := []core.DiffChar{
			sameChar("Line one", 0, 0, 0, 0, 0, 0),
			sameChar("\n", 8, 8, 0, 0, 8, 8),
			oldChar("L", 9, 1, 0),
			newChar("Mod", 9, 1, 0),
			sameChar("i", 10, 12, 1, 1, 1, 3),
			oldChar("n", 11, 1, 2),
			newChar("fi", 13, 1, 4),
			sameChar("e", 12, 15, 1, 1, 3, 6),
			newChar("d", 16, 1, 7),
			sameChar(" ", 13, 17, 1, 1, 4, 8),
			oldChar("two", 14, 1, 5),
			newChar("line", 18, 1, 9),
			sameChar("\n", 17, 22, 1, 1, 8, 13),
			sameChar("Line three", 18, 23, 2, 2, 0, 0),
		}
		compareDiffChars(t, got, want)
	})

	t.Run("should track line indices when adding new lines", func(t *testing.T) {
		oldContent := "First line\nLast line"
		newContent := "First line\nMiddle line\nAnother middle\nLast line"
		got := MyersCharDiff(oldContent, newContent)
		want := []core.DiffChar{
			sameChar("First line", 0, 0, 0, 0, 0, 0),
			sameChar("\n", 10, 10, 0, 0, 10, 10),
			newChar("Middle line", 11, 1, 0),
			newChar("\n", 22, 1, 11),
			newChar("Another middle", 23, 2, 0),
			newChar("\n", 37, 2, 14),
			sameChar("Last line", 11, 38, 1, 3, 0, 0),
		}
		compareDiffChars(t, got, want)
	})

	t.Run("should track line indices when removing lines", func(t *testing.T) {
		oldContent := "Start\nLine to remove\nAnother to remove\nEnd"
		newContent := "Start\nEnd"
		got := MyersCharDiff(oldContent, newContent)
		want := []core.DiffChar{
			sameChar("Start", 0, 0, 0, 0, 0, 0),
			sameChar("\n", 5, 5, 0, 0, 5, 5),
			oldChar("Line to remove", 6, 1, 0),
			oldChar("\n", 20, 1, 14),
			oldChar("Another to remove", 21, 2, 0),
			oldChar("\n", 38, 2, 17),
			sameChar("End", 39, 6, 3, 1, 0, 0),
		}
		compareDiffChars(t, got, want)
	})
}
