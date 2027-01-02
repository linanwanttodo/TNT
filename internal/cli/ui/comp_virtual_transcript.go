// 长转录的虚拟窗口：只挂载视口附近的条目，其余用占位高度代替。
//
// 来源：extensions/cli/src/ui/components/VirtualTranscript.tsx
package ui

import (
	"math"
	"strings"
)

// VirtualItem 是虚拟转录的一条内容。
type VirtualItem struct {
	Key      string
	Node     string
	Estimate *int
	// ClickKeys 与 Node 的行一一对应，记录每行的点击键（可为空）。
	ClickKeys []string
}

// OVERSCAN_VIEWPORTS 是视口上下额外渲染的视口比例。
const OVERSCAN_VIEWPORTS = 0.25

// ASSUMED_VIEWPORT_ROWS 是首次测量前的假设视口高度。
const ASSUMED_VIEWPORT_ROWS = 24

// DEFAULT_ESTIMATE 是没有估算时的默认行数。
const DEFAULT_ESTIMATE = 3

// ClampRows 把行数夹到 1..4000；NaN 回退默认值。
func ClampRows(value float64) int {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return DEFAULT_ESTIMATE
	}
	rounded := int(math.Round(value))
	if rounded < 1 {
		return 1
	}
	if rounded > 4000 {
		return 4000
	}
	return rounded
}

// ItemAtRow 用二分查找定位覆盖某行的条目。
func ItemAtRow(offsets []int, rows []int, row int) int {
	low := 0
	high := len(offsets) - 1
	candidate := -1
	for low <= high {
		middle := (low + high) >> 1
		if offsets[middle] <= row {
			candidate = middle
			low = middle + 1
		} else {
			high = middle - 1
		}
	}
	if candidate < 0 {
		return -1
	}
	if offsets[candidate]+rows[candidate] > row {
		return candidate
	}
	return -1
}

// VirtualWindowOptions 是可见窗口计算输入。
type VirtualWindowOptions struct {
	Lengths       []int
	Offsets       []int
	Total         int
	ScrollTop     int
	ViewportRows  int
	SelectionRows *SelectionRows
}

// VisibleWindow 返回应挂载的条目起止索引（含端点）。
func VisibleWindow(options VirtualWindowOptions) (int, int) {
	lengths := options.Lengths
	offsets := options.Offsets
	if len(lengths) == 0 {
		return 0, -1
	}
	effectiveHeight := options.ViewportRows
	if effectiveHeight == 0 {
		effectiveHeight = ASSUMED_VIEWPORT_ROWS
	}
	overscan := int(float64(effectiveHeight) * OVERSCAN_VIEWPORTS)
	atTail := len(lengths) > 0 && options.ScrollTop+effectiveHeight >= options.Total-1

	start := 0
	end := len(lengths) - 1

	if atTail {
		covered := 0
		start = end
		for start >= 0 && covered < effectiveHeight+overscan {
			covered += lengths[start]
			start--
		}
		start++
		if start < 0 {
			start = 0
		}
	} else {
		windowTop := options.ScrollTop - overscan
		if windowTop < 0 {
			windowTop = 0
		}
		windowBottom := options.ScrollTop + effectiveHeight + overscan
		start = 0
		for index := 0; index < len(lengths); index++ {
			if offsets[index]+lengths[index] > windowTop {
				start = index
				break
			}
		}
		end = len(lengths) - 1
		for index := start; index < len(lengths); index++ {
			if offsets[index] > windowBottom {
				end = index - 1
				if end < start {
					end = start
				}
				break
			}
		}
	}

	if options.SelectionRows == nil {
		return start, end
	}
	for index := 0; index < len(lengths); index++ {
		top := offsets[index]
		bottom := top + lengths[index]
		if bottom <= options.SelectionRows.Start {
			continue
		}
		if top > options.SelectionRows.End {
			break
		}
		if index < start {
			start = index
		}
		if index > end {
			end = index
		}
	}
	return start, end
}

// VirtualGeometry 是用于鼠标命中测试的盒引用（Go 侧只记录是否已发布）。
type VirtualGeometry struct {
	Content  bool
	Viewport bool
}

// VirtualTranscriptState 保存跨渲染的高度缓存与测量状态。
type VirtualTranscriptState struct {
	Heights        map[string]int
	MeasuredNodes  map[string]string
	ViewportHeight int
	Width          int
	Geometry       *VirtualGeometry
	MeasureCalls   int
}

// NewVirtualTranscriptState 创建空缓存状态。
func NewVirtualTranscriptState() *VirtualTranscriptState {
	return &VirtualTranscriptState{
		Heights:       map[string]int{},
		MeasuredNodes: map[string]string{},
	}
}

// VirtualTranscriptRenderResult 是一次渲染的可见行与度量。
type VirtualTranscriptRenderResult struct {
	// Lines 是视口里可见的行（按滚动位置裁剪后）。
	Lines []string
	// LineKeys 与 Lines 一一对应：每行的点击键。
	LineKeys []string
	// MountedKeys 是本次挂载（渲染）的条目键，含视口外的 overscan 与选区条目。
	MountedKeys  []string
	Metrics      ScrollViewMetrics
	Shift        int
	MountedCount int
}

// itemLines 返回条目的行（Node 可能包含多行）。
func virtualItemLines(node string) []string {
	if node == "" {
		return []string{""}
	}
	return strings.Split(node, "\n")
}

func virtualItemHeight(item VirtualItem) int {
	return ClampRows(float64(len(virtualItemLines(item.Node))))
}

// ResetWidth 在宽度变化时清空高度缓存：换行会改变每一段的高度。
func (s *VirtualTranscriptState) ResetWidth(width int) {
	if width == s.Width {
		return
	}
	s.Width = width
	s.Heights = map[string]int{}
	s.MeasuredNodes = map[string]string{}
}

// Render 计算可见窗口并测量挂载条目的高度（节点未变的条目不重测），
// 返回视口可见的行与每行点击键。
func (s *VirtualTranscriptState) Render(items []VirtualItem, scrollTop int, viewportHeight int, selectionRows *SelectionRows, width int) VirtualTranscriptRenderResult {
	if width > 0 {
		s.ResetWidth(width)
	}
	rows := make([]int, len(items))
	offsets := make([]int, len(items))
	total := 0
	for i, item := range items {
		height, ok := s.Heights[item.Key]
		if !ok || s.MeasuredNodes[item.Key] != item.Node {
			// 条目内容变了（展开/折叠）时旧高度已过期，先用新内容的行数估算，
			// 否则可见窗口会按旧高度选错位置，整帧看起来空白。
			estimate := DEFAULT_ESTIMATE
			if item.Estimate != nil {
				estimate = *item.Estimate
			}
			height = ClampRows(float64(estimate))
		}
		rows[i] = height
		offsets[i] = total
		total += height
	}
	start, end := VisibleWindow(VirtualWindowOptions{
		Lengths:       rows,
		Offsets:       offsets,
		Total:         total,
		ScrollTop:     scrollTop,
		ViewportRows:  viewportHeight,
		SelectionRows: selectionRows,
	})
	result := VirtualTranscriptRenderResult{
		Metrics: ScrollViewMetrics{ContentHeight: total, ViewportHeight: viewportHeight},
	}
	if start > end || start < 0 || end >= len(items) {
		return result
	}

	anchoredIndex := ItemAtRow(offsets, rows, scrollTop)
	anchorTop := 0
	if anchoredIndex >= 0 {
		anchorTop = offsets[anchoredIndex]
	}
	changed := false
	mounted := items[start : end+1]
	mountedLines := make([]string, 0, end-start+1)
	mountedKeys := make([]string, 0, end-start+1)
	for _, item := range mounted {
		if s.MeasuredNodes[item.Key] != item.Node || s.Heights[item.Key] == 0 {
			s.MeasureCalls++
			s.MeasuredNodes[item.Key] = item.Node
			measured := virtualItemHeight(item)
			if s.Heights[item.Key] != measured {
				s.Heights[item.Key] = measured
				changed = true
			}
		}
		lines := virtualItemLines(item.Node)
		mountedLines = append(mountedLines, lines...)
		for lineIndex := range lines {
			key := ""
			if lineIndex < len(item.ClickKeys) {
				key = item.ClickKeys[lineIndex]
			}
			mountedKeys = append(mountedKeys, key)
		}
		result.MountedKeys = append(result.MountedKeys, item.Key)
	}
	if changed && anchoredIndex >= 0 {
		nextTop := 0
		for index := 0; index < anchoredIndex && index < len(items); index++ {
			height, ok := s.Heights[items[index].Key]
			if !ok {
				estimate := DEFAULT_ESTIMATE
				if items[index].Estimate != nil {
					estimate = *items[index].Estimate
				}
				height = ClampRows(float64(estimate))
			}
			nextTop += height
		}
		result.Shift = nextTop - anchorTop
	}

	offsetWithinStart := offsets[start]
	visibleOffset := scrollTop - offsetWithinStart
	if visibleOffset < 0 {
		visibleOffset = 0
	}
	frameEnd := visibleOffset + viewportHeight
	if viewportHeight <= 0 || frameEnd > len(mountedLines) {
		frameEnd = len(mountedLines)
	}
	if visibleOffset < len(mountedLines) {
		result.Lines = append([]string(nil), mountedLines[visibleOffset:frameEnd]...)
		result.LineKeys = append([]string(nil), mountedKeys[visibleOffset:frameEnd]...)
	}
	result.MountedCount = len(mounted)
	if s.Geometry != nil {
		s.Geometry.Content = true
		s.Geometry.Viewport = true
	}
	return result
}
