// 全屏差异查看器测试：视窗算术、hunk 定位、滚动/翻页、n/p 跳转与长行折行。
//
// 来源：extensions/cli/src/ui/DiffViewer.test.tsx
package ui

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func tnt250DiffWith(count int) string {
	added := make([]string, 0, count)
	for i := 1; i <= count; i++ {
		added = append(added, "+row-"+strconvItoaTNT250(i))
	}
	lines := []string{
		"--- a/file.ts",
		"+++ b/file.ts",
		"@@ -1,1 +1,2 @@",
		"+first-hunk",
		" context",
		"@@ -" + strconvItoaTNT250(count) + ",1 +" + strconvItoaTNT250(count) + "," + strconvItoaTNT250(count) + " @@",
	}
	lines = append(lines, added...)
	return strings.Join(lines, "\n")
}

func strconvItoaTNT250(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func TestTNT250DiffViewport(t *testing.T) {
	t.Run("keeps the window inside the rows it has", func(t *testing.T) {
		cases := []struct {
			total, offset, height int
			want                  uiDiffWindow
		}{
			{100, 0, 10, uiDiffWindow{Offset: 0, End: 10}},
			{100, 95, 10, uiDiffWindow{Offset: 90, End: 100}},
			{4, 40, 10, uiDiffWindow{Offset: 0, End: 4}},
			{0, 3, 10, uiDiffWindow{Offset: 0, End: 0}},
		}
		for _, tc := range cases {
			if got := uiDiffWindowFor(tc.total, tc.offset, tc.height); got != tc.want {
				t.Fatalf("uiDiffWindowFor(%d,%d,%d) = %+v, want %+v", tc.total, tc.offset, tc.height, got, tc.want)
			}
		}
	})

	t.Run("counts hunk positions in the rows the viewer scrolls", func(t *testing.T) {
		lines := []DiffLine{
			{Type: DiffLineHunk}, {Type: DiffLineAdd}, {Type: DiffLineContext},
			{Type: DiffLineHunk}, {Type: DiffLineDel},
		}
		if got := uiHunkDisplayRows(lines); !reflect.DeepEqual(got, []int{0, 2}) {
			t.Fatalf("uiHunkDisplayRows = %v, want [0 2]", got)
		}
		if got := uiHunkRows([]DiffLine{{Type: DiffLineHunk}, {Type: DiffLineAdd}}); !reflect.DeepEqual(got, []int{0}) {
			t.Fatalf("uiHunkRows = %v, want [0]", got)
		}
	})

	t.Run("jumps to the next and previous hunk, not to the current one", func(t *testing.T) {
		rows := uiHunkRows([]DiffLine{{Type: DiffLineHunk}, {Type: DiffLineAdd}, {Type: DiffLineHunk}, {Type: DiffLineAdd}})
		if !reflect.DeepEqual(rows, []int{0, 2}) {
			t.Fatalf("rows = %v", rows)
		}
		if v, ok := uiNextHunk(rows, 0, 1); !ok || v != 2 {
			t.Fatalf("nextHunk(0,1) = (%d,%v), want (2,true)", v, ok)
		}
		if v, ok := uiNextHunk(rows, 1, 1); !ok || v != 2 {
			t.Fatalf("nextHunk(1,1) = (%d,%v), want (2,true)", v, ok)
		}
		if _, ok := uiNextHunk(rows, 2, 1); ok {
			t.Fatal("nextHunk(2,1) should be none")
		}
		if v, ok := uiNextHunk(rows, 2, -1); !ok || v != 0 {
			t.Fatalf("nextHunk(2,-1) = (%d,%v), want (0,true)", v, ok)
		}
		if _, ok := uiNextHunk(rows, 0, -1); ok {
			t.Fatal("nextHunk(0,-1) should be none")
		}
	})
}

func TestTNT250DiffViewer(t *testing.T) {
	t.Run("shows the file, the counts and where in the change the reader is", func(t *testing.T) {
		model := NewDiffViewerModel(tnt250DiffWith(30), DiffViewerOptions{OnClose: func() {}})
		frame := model.View().Content
		for _, want := range []string{"file.ts", "+31", "hunk 1/2", "lines 1-"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
	})

	t.Run("scrolls the window instead of clipping the change", func(t *testing.T) {
		closed := 0
		model := NewDiffViewerModel(tnt250DiffWith(200), DiffViewerOptions{OnClose: func() { closed++ }})
		before := model.View().Content
		if strings.Contains(before, "row-200") {
			t.Fatalf("frame unexpectedly includes row-200:\n%s", before)
		}
		for i := 0; i < 3; i++ {
			model.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
		}
		if model.View().Content == before {
			t.Fatal("frame did not change after paging down")
		}
		model.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		if closed != 1 {
			t.Fatalf("onClose calls = %d, want 1", closed)
		}
	})

	t.Run("jumps between hunks with n and p", func(t *testing.T) {
		model := NewDiffViewerModel(tnt250DiffWith(200), DiffViewerOptions{OnClose: func() {}})
		model.Update(tea.KeyPressMsg{Text: "n"})
		if !strings.Contains(model.View().Content, "hunk 2/2") {
			t.Fatalf("frame:\n%s", model.View().Content)
		}
	})

	t.Run("wraps a line too long for the terminal and keeps its tail", func(t *testing.T) {
		long := strings.Repeat("x", 240)
		diffContent := strings.Join([]string{
			"--- a/f.ts", "+++ b/f.ts", "@@ -1,1 +1,1 @@", "+" + long,
		}, "\n")
		model := NewDiffViewerModel(diffContent, DiffViewerOptions{OnClose: func() {}})
		frame := model.View().Content
		rows := strings.Split(frame, "\n")
		maxWidth := 0
		tailRows := 0
		for _, row := range rows {
			if width := ansi.StringWidth(row); width > maxWidth {
				maxWidth = width
			}
			if strings.Contains(row, "xxxxxxxxxx") {
				tailRows++
			}
		}
		if maxWidth > 100 {
			t.Fatalf("max row width = %d, want <= 100", maxWidth)
		}
		if tailRows <= 1 {
			t.Fatalf("long line did not wrap; rows containing x = %d", tailRows)
		}
	})
}
