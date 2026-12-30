// 测试：addIndentation 的缩进附加与错误传播。
//
// 来源：core/edit/streamDiffLines.vitest.ts
package edit

import (
	"iter"
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func diffLineSeq(lines []core.DiffLine) iter.Seq[core.DiffLine] {
	return func(yield func(core.DiffLine) bool) {
		for _, line := range lines {
			if !yield(line) {
				return
			}
		}
	}
}

func collectDiffLines(seq iter.Seq[core.DiffLine]) []core.DiffLine {
	out := []core.DiffLine{}
	for line := range seq {
		out = append(out, line)
	}
	return out
}

func TestAddIndentation(t *testing.T) {
	cases := []struct {
		name        string
		lines       []core.DiffLine
		indentation string
		want        []core.DiffLine
	}{
		{
			"adds indentation to each line",
			[]core.DiffLine{
				{DiffObject: core.DiffObject{Type: "same"}, Line: "Line 1"},
				{DiffObject: core.DiffObject{Type: "new"}, Line: "Line 2"},
				{DiffObject: core.DiffObject{Type: "old"}, Line: "Line 3"},
			},
			"  ",
			[]core.DiffLine{
				{DiffObject: core.DiffObject{Type: "same"}, Line: "  Line 1"},
				{DiffObject: core.DiffObject{Type: "new"}, Line: "  Line 2"},
				{DiffObject: core.DiffObject{Type: "old"}, Line: "  Line 3"},
			},
		},
		{
			"empty generator",
			[]core.DiffLine{},
			"\t",
			[]core.DiffLine{},
		},
		{
			"no indentation",
			[]core.DiffLine{{DiffObject: core.DiffObject{Type: "same"}, Line: "Line 1"}},
			"",
			[]core.DiffLine{{DiffObject: core.DiffObject{Type: "same"}, Line: "Line 1"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := collectDiffLines(AddIndentation(diffLineSeq(tc.lines), tc.indentation))
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
