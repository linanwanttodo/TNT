// 文本范围测试：并集、位置比较与交集。
// 来源：core/util/ranges.vitest.ts
package util

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func pos(line, character int) core.Position {
	return core.Position{Line: line, Character: character}
}

func rng(startLine, startChar, endLine, endChar int) core.Range {
	return core.Range{Start: pos(startLine, startChar), End: pos(endLine, endChar)}
}

func TestUnion(t *testing.T) {
	rangeA := rng(1, 0, 3, 5)
	rangeB := rng(2, 3, 4, 2)

	cases := []struct {
		name string
		a, b core.Range
		want core.Range
	}{
		{"overlapping ranges", rangeA, rangeB, rng(1, 0, 4, 2)},
		{"identical ranges", rangeA, rangeA, rangeA},
		{"adjacent non-overlapping", rangeA, rng(3, 5, 4, 2), rng(1, 0, 4, 2)},
		{"one range within the other", rangeA, rng(2, 1, 2, 4), rangeA},
		{"disjoint ranges", rangeA, rng(4, 3, 5, 1), rng(1, 0, 5, 1)},
		{"same start and end lines", rng(1, 0, 1, 5), rng(1, 3, 1, 7), rng(1, 0, 1, 7)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Union(tc.a, tc.b); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestMaxMinPosition(t *testing.T) {
	pos1 := pos(1, 5)
	pos2 := pos(2, 3)
	pos3 := pos(1, 7)
	pos4 := pos(2, 3)

	if got := MaxPosition(pos1, pos2); got != pos2 {
		t.Errorf("max line = %#v", got)
	}
	if got := MaxPosition(pos1, pos3); got != pos3 {
		t.Errorf("max char = %#v", got)
	}
	if got := MaxPosition(pos2, pos4); got != pos2 {
		t.Errorf("max equal = %#v", got)
	}
	if got := MaxPosition(pos(-1, 0), pos1); got != pos1 {
		t.Errorf("max negative line = %#v", got)
	}
	if got := MaxPosition(pos(1, -1), pos1); got != pos1 {
		t.Errorf("max negative char = %#v", got)
	}

	if got := MinPosition(pos1, pos2); got != pos1 {
		t.Errorf("min line = %#v", got)
	}
	if got := MinPosition(pos1, pos3); got != pos1 {
		t.Errorf("min char = %#v", got)
	}
	if got := MinPosition(pos2, pos4); got != pos2 {
		t.Errorf("min equal = %#v", got)
	}
	if got := MinPosition(pos(-1, 0), pos1); got != pos(-1, 0) {
		t.Errorf("min negative line = %#v", got)
	}
	if got := MinPosition(pos(1, -1), pos1); got != pos(1, -1) {
		t.Errorf("min negative char = %#v", got)
	}
}

func TestIntersection(t *testing.T) {
	rangeA := rng(1, 0, 3, 5)
	rangeB := rng(2, 2, 4, 0)

	cases := []struct {
		name string
		a, b core.Range
		want *core.Range
	}{
		{"overlapping ranges", rangeA, rangeB, ptrRange(rng(2, 2, 3, 5))},
		{"non-overlapping ranges", rng(1, 0, 2, 0), rng(3, 0, 4, 0), nil},
		{"single line non-overlapping", rng(1, 0, 1, 2), rng(1, 3, 1, 5), nil},
		{"one range within another", rng(1, 0, 4, 5), rng(2, 2, 3, 3), ptrRange(rng(2, 2, 3, 3))},
		{"touching at the edge", rng(1, 0, 2, 0), rng(2, 0, 3, 0), ptrRange(rng(2, 0, 2, 0))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Intersection(tc.a, tc.b)
			if tc.want == nil {
				if got != nil {
					t.Errorf("got %#v, want nil", got)
				}
				return
			}
			if got == nil || !reflect.DeepEqual(*got, *tc.want) {
				t.Errorf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}

func ptrRange(r core.Range) *core.Range { return &r }

func TestGetRangeInString(t *testing.T) {
	content := "Line 1\nLine 2\nLine 3"
	if got := GetRangeInString(content, rng(0, 0, 0, 4)); got != "Line" {
		t.Errorf("same line = %q", got)
	}
	if got := GetRangeInString(content, rng(0, 2, 2, 3)); got != "ne 1\nLine 2\nLin" {
		t.Errorf("multi line = %q", got)
	}
	if got := GetRangeInString(content, rng(2, 0, 1, 0)); got != "" {
		t.Errorf("reversed = %q", got)
	}
}
