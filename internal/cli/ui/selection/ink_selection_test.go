// selection/inkSelection 的单元测试，逐条对应 TS 的 inkSelection.test.tsx。
// TS 用 ink-testing-library 渲染真实布局；Go 无 Ink，直接用同样的布局盒构造
// transcript 几何（4 行视口、12 行内容、内容随 scrollTop 平移、每行左侧 1 格留白）。
//
// 来源：extensions/cli/src/ui/selection/inkSelection.test.tsx
package selection

import (
	"fmt"
	"strings"
	"testing"
)

const (
	inkTestRows     = 12
	inkTestViewport = 4
)

func mountInkTranscript(scrollTop int) TranscriptGeometry {
	content := &DOMElement{X: 0, Y: -scrollTop, Width: 30, Height: inkTestRows}
	for i := 0; i < inkTestRows; i++ {
		text := fmt.Sprintf("row %d alpha beta", i)
		// 文本节点坐标相对内容盒（Ink hitTest 的局部坐标）。
		content.Children = append(content.Children, &DOMElement{
			X:      1,
			Y:      i,
			Width:  len(text),
			Height: 1,
			Text:   text,
			Order:  i,
		})
	}
	viewport := &DOMElement{X: 0, Y: 0, Width: 30, Height: inkTestViewport}
	return TranscriptGeometry{Content: content, Viewport: viewport}
}

func TestInkSelectionMapsScreenRowThroughScrollOffset(t *testing.T) {
	geometry := mountInkTranscript(3)
	cases := []struct {
		row, col int
		ok       bool
		want     Cell
	}{
		{0, 0, true, Cell{Row: 3, Col: 0}},
		{3, 5, true, Cell{Row: 6, Col: 5}},
		{4, 0, false, Cell{}},
		{-1, 0, false, Cell{}},
		{0, 99, false, Cell{}},
	}
	for _, tc := range cases {
		got, ok := CellAtScreen(geometry, tc.row, tc.col)
		if ok != tc.ok {
			t.Fatalf("CellAtScreen(%d,%d) ok=%v, want %v", tc.row, tc.col, ok, tc.ok)
		}
		if ok && got != tc.want {
			t.Fatalf("CellAtScreen(%d,%d) = %+v, want %+v", tc.row, tc.col, got, tc.want)
		}
	}
}

func TestInkSelectionClampsDraggedEnd(t *testing.T) {
	geometry := mountInkTranscript(3)
	if got, ok := ClampedCell(geometry, -4, 2); !ok || got != (Cell{Row: 3, Col: 2}) {
		t.Fatalf("clamp above: got %+v ok=%v", got, ok)
	}
	if got, ok := ClampedCell(geometry, 40, 2); !ok || got != (Cell{Row: 6, Col: 2}) {
		t.Fatalf("clamp below: got %+v ok=%v", got, ok)
	}
	if !IsInsideViewport(geometry, 1) {
		t.Fatal("row 1 should be inside")
	}
	if IsInsideViewport(geometry, 9) {
		t.Fatal("row 9 should be outside")
	}
}

func TestInkSelectionSelectsClippedRows(t *testing.T) {
	geometry := mountInkTranscript(3)
	selection := &InkSelection{}
	applied := ApplyCellRange(selection, geometry, Cell{Row: 1, Col: 2}, Cell{Row: 8, Col: 6})
	if !applied {
		t.Fatal("applyCellRange should succeed")
	}
	if !HasInkSelection(selection) {
		t.Fatal("selection should be non-empty")
	}
	text := NormalizeCopiedText(SelectedText(selection))
	want := []string{
		"ow 1 alpha beta",
		"row 2 alpha beta",
		"row 3 alpha beta",
		"row 4 alpha beta",
		"row 5 alpha beta",
		"row 6 alpha beta",
		"row 7 alpha beta",
		"row 8",
	}
	got := strings.Split(text, "\n")
	if len(got) != len(want) {
		t.Fatalf("lines = %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("line %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestInkSelectionSameTextEitherDirection(t *testing.T) {
	geometry := mountInkTranscript(0)
	selection := &InkSelection{}
	ApplyCellRange(selection, geometry, Cell{Row: 0, Col: 3}, Cell{Row: 2, Col: 6})
	forwards := SelectedText(selection)
	ApplyCellRange(selection, geometry, Cell{Row: 2, Col: 6}, Cell{Row: 0, Col: 3})
	if SelectedText(selection) != forwards {
		t.Fatalf("reverse = %q, want %q", SelectedText(selection), forwards)
	}
}

func TestInkSelectionClearsHighlight(t *testing.T) {
	geometry := mountInkTranscript(0)
	selection := &InkSelection{}
	ApplyCellRange(selection, geometry, Cell{Row: 0, Col: 0}, Cell{Row: 1, Col: 4})
	if !HasInkSelection(selection) {
		t.Fatal("expected selection")
	}
	ClearInkSelection(selection)
	if HasInkSelection(selection) {
		t.Fatal("expected cleared selection")
	}
	if SelectedText(selection) != "" {
		t.Fatalf("selected text = %q", SelectedText(selection))
	}
}

func TestInkSelectionEmptyGeometry(t *testing.T) {
	selection := &InkSelection{}
	empty := TranscriptGeometry{}
	if _, ok := CellAtScreen(empty, 0, 0); ok {
		t.Fatal("cellAtScreen on empty geometry must fail")
	}
	if _, ok := ClampedCell(empty, 0, 0); ok {
		t.Fatal("clampedCell on empty geometry must fail")
	}
	if ApplyCellRange(selection, empty, Cell{Row: 0, Col: 0}, Cell{Row: 1, Col: 1}) {
		t.Fatal("applyCellRange on empty geometry must return false")
	}
}
