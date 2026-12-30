// selection/composerSelection 的单元测试，逐条对应 TS 的 composerSelection.test.ts。
//
// 来源：extensions/cli/src/ui/selection/composerSelection.test.ts
package selection

import "testing"

func TestComposerSelectionVisualColFromX(t *testing.T) {
	cases := []struct {
		line string
		x    int
		want int
	}{
		{"hello", 0, 0},
		{"hello", 3, 3},
		{"hello", 99, 5},
		{"你好a", 0, 0},
		{"你好a", 2, 1},
		{"你好a", 4, 2},
	}
	for _, tc := range cases {
		if got := VisualColFromX(tc.line, tc.x); got != tc.want {
			t.Fatalf("VisualColFromX(%q, %d) = %d, want %d", tc.line, tc.x, got, tc.want)
		}
	}
}

func TestComposerSelectionClampVisualPoint(t *testing.T) {
	lines := []string{"abc", "de"}
	if got := ClampVisualPoint(VisualPoint{Row: -2, Col: -1}, lines); got != (VisualPoint{Row: 0, Col: 0}) {
		t.Fatalf("clamp negative: got %+v", got)
	}
	if got := ClampVisualPoint(VisualPoint{Row: 9, Col: 99}, lines); got != (VisualPoint{Row: 1, Col: 2}) {
		t.Fatalf("clamp overflow: got %+v", got)
	}
}

func TestComposerSelectionOnVisualLine(t *testing.T) {
	rangeSel := &ComposerSelectionRange{
		Anchor: VisualPoint{Row: 0, Col: 1},
		Focus:  VisualPoint{Row: 1, Col: 2},
	}
	if got := SelectionOnVisualLine(rangeSel, 0, "abcd"); got == nil || *got != (VisualLineSelection{Start: 1, End: 4}) {
		t.Fatalf("row 0: got %+v", got)
	}
	if got := SelectionOnVisualLine(rangeSel, 1, "efgh"); got == nil || *got != (VisualLineSelection{Start: 0, End: 2}) {
		t.Fatalf("row 1: got %+v", got)
	}
	if got := SelectionOnVisualLine(rangeSel, 2, "ijkl"); got != nil {
		t.Fatalf("row 2: expected nil, got %+v", got)
	}
}

func TestComposerSelectionSelectedVisualTextWrappedRows(t *testing.T) {
	lines := []string{"abcdef", "gh", "ij"}
	visualMap := [][2]int{{0, 0}, {0, 6}, {1, 0}}
	rangeSel := &ComposerSelectionRange{
		Anchor: VisualPoint{Row: 0, Col: 3},
		Focus:  VisualPoint{Row: 2, Col: 2},
	}
	if got := SelectedVisualText(rangeSel, lines, visualMap); got != "defgh\nij" {
		t.Fatalf("got %q, want %q", got, "defgh\nij")
	}
}

func TestComposerSelectionWordRangeInLine(t *testing.T) {
	cases := []struct {
		line string
		col  int
		want VisualLineSelection
	}{
		{"hello world", 7, VisualLineSelection{Start: 6, End: 11}},
		{"foo_bar + baz", 2, VisualLineSelection{Start: 0, End: 7}},
		{"foo_bar + baz", 10, VisualLineSelection{Start: 10, End: 13}},
		{"foo_bar + baz", 8, VisualLineSelection{Start: 8, End: 9}},
	}
	for _, tc := range cases {
		if got := WordRangeInLine(tc.line, tc.col); got != tc.want {
			t.Fatalf("WordRangeInLine(%q, %d) = %+v, want %+v", tc.line, tc.col, got, tc.want)
		}
	}
}

func TestComposerSelectionMovedBeyondClickThreshold(t *testing.T) {
	if VisualMovedBeyondClickThreshold(VisualPoint{Row: 1, Col: 2}, VisualPoint{Row: 1, Col: 2}) {
		t.Fatal("same point must be a click")
	}
	if !VisualMovedBeyondClickThreshold(VisualPoint{Row: 1, Col: 2}, VisualPoint{Row: 1, Col: 3}) {
		t.Fatal("column travel must be a drag")
	}
	if !VisualMovedBeyondClickThreshold(VisualPoint{Row: 1, Col: 2}, VisualPoint{Row: 2, Col: 2}) {
		t.Fatal("row travel must be a drag")
	}
}

func TestComposerSelectionBoundaryRows(t *testing.T) {
	rangeSel := &ComposerSelectionRange{
		Anchor: VisualPoint{Row: 0, Col: 3},
		Focus:  VisualPoint{Row: 1, Col: 2},
	}
	text := SelectedVisualText(rangeSel, []string{"abc", "defg"}, [][2]int{{0, 0}, {0, 1}})
	if text != "de" {
		t.Fatalf("got %q, want %q", text, "de")
	}
}
