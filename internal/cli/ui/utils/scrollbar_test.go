// 滚动条几何测试。
// 来源：extensions/cli/src/ui/utils/scrollbar.test.ts
package utils

import (
	"reflect"
	"testing"
)

func TestScrollbarGeometry(t *testing.T) {
	t.Run("hides the bar when the content fits the viewport", func(t *testing.T) {
		got := ComputeScrollbarGeometry(0, 10, 10)
		want := ScrollbarGeometry{Scrollable: false, TrackHeight: 10, ThumbTop: 0, ThumbHeight: 0}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("scales the thumb to the viewport/content ratio", func(t *testing.T) {
		geometry := ComputeScrollbarGeometry(0, 10, 40)
		if !geometry.Scrollable {
			t.Fatal("should be scrollable")
		}
		if geometry.ThumbHeight != 3 { // round(100 / 40)
			t.Fatalf("thumbHeight = %d, want 3", geometry.ThumbHeight)
		}
		if geometry.ThumbTop != 0 {
			t.Fatalf("thumbTop = %d, want 0", geometry.ThumbTop)
		}
	})

	t.Run("keeps the thumb at least one row tall", func(t *testing.T) {
		if got := ComputeScrollbarGeometry(0, 10, 10_000).ThumbHeight; got != 1 {
			t.Fatalf("thumbHeight = %d, want 1", got)
		}
	})

	t.Run("moves the thumb to the bottom at max scroll", func(t *testing.T) {
		if got := ComputeScrollbarGeometry(30, 10, 40).ThumbTop; got != 7 { // 轨道 10 - 滑块 3
			t.Fatalf("thumbTop = %d, want 7", got)
		}
	})

	t.Run("clamps the thumb inside the track on out-of-range offsets", func(t *testing.T) {
		if got := ComputeScrollbarGeometry(-5, 10, 40).ThumbTop; got != 0 {
			t.Fatalf("negative scroll thumbTop = %d, want 0", got)
		}
		if got := ComputeScrollbarGeometry(999, 10, 40).ThumbTop; got != 7 {
			t.Fatalf("overscroll thumbTop = %d, want 7", got)
		}
	})
}
