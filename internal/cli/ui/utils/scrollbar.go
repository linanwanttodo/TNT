// 单列轨道上的滚动条几何：滑块长度来自视口/内容比，位置来自滚动比例，始终夹在轨道内。
// 来源：extensions/cli/src/ui/utils/scrollbar.ts
package utils

import "math"

// ScrollbarGeometry 是滚动条在轨道上的几何信息。
type ScrollbarGeometry struct {
	// Scrollable 为 false 时内容不需要滚动，也不应画滚动条。
	Scrollable bool
	// TrackHeight 是轨道占用的行数（视口高度）。
	TrackHeight int
	// ThumbTop 是滑块在轨道内的首行。
	ThumbTop int
	// ThumbHeight 是滑块高度，可滚动时至少为 1 行。
	ThumbHeight int
}

// ComputeScrollbarGeometry 由滚动偏移、视口高度与内容高度算出滚动条几何。
// 对应 TS 的 scrollbarGeometry（与类型 ScrollbarGeometry 同名，故加 Compute 前缀）。
func ComputeScrollbarGeometry(scrollTop, viewportHeight, contentHeight float64) ScrollbarGeometry {
	if viewportHeight <= 0 || contentHeight <= viewportHeight {
		return ScrollbarGeometry{
			Scrollable:  false,
			TrackHeight: int(math.Max(0, math.Floor(viewportHeight))),
			ThumbTop:    0,
			ThumbHeight: 0,
		}
	}

	trackHeight := int(math.Floor(viewportHeight))
	thumbHeight := int(math.Max(1, math.Round((viewportHeight*viewportHeight)/contentHeight)))
	maxScroll := contentHeight - viewportHeight
	unclamped := math.Round(float64(trackHeight-thumbHeight) * math.Max(0, scrollTop) / maxScroll)
	thumbTop := math.Max(0, math.Min(float64(trackHeight-thumbHeight), unclamped))

	return ScrollbarGeometry{
		Scrollable:  true,
		TrackHeight: trackHeight,
		ThumbTop:    int(thumbTop),
		ThumbHeight: thumbHeight,
	}
}
