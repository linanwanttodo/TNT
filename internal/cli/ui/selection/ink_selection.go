// 鼠标单元格到文本选区之间的桥接。
//
// TS 版直接调用 Ink 的 DOM（hitTest / Range / Selection）把布局网格映射回文本节点。
// Go 版没有 Ink，这里保留同一套几何与文档顺序模型：TranscriptGeometry 由
// DOMElement 盒模型表示（Bubble Tea 侧可按同一结构上报），选区保存在文本坐标上，
// 因此滚动时仍落在同一段对话文字上。
//
// 来源：extensions/cli/src/ui/selection/inkSelection.ts
package selection

import "strings"

// DOMElement 是 Ink DOMElement 的最小替身：布局盒 + 可选的文本内容。
// 文本节点以 Text 非空、Children 为空表示；Order 标记文档顺序。
type DOMElement struct {
	X, Y, Width, Height int
	Text                string
	Children            []*DOMElement
	Order               int
}

// BoundingBox 返回元素的布局盒。
func (e *DOMElement) BoundingBox() (x, y, width, height int) {
	if e == nil {
		return 0, 0, 0, 0
	}
	return e.X, e.Y, e.Width, e.Height
}

// TranscriptGeometry 是 transcript 的内容列与裁剪视口。
type TranscriptGeometry struct {
	// Content 是承载 transcript 行的列，布局盒随滚动偏移平移。
	Content *DOMElement
	// Viewport 是观察这些行的裁剪窗口。
	Viewport *DOMElement
}

// TextPoint 是文本节点内的一个位置。
type TextPoint struct {
	Node   *DOMElement
	Offset int
}

// TranscriptWindow 是视口窗口的屏幕坐标。
type TranscriptWindow struct {
	// Top 是视口第一行的屏幕行。
	Top int
	// Bottom 是视口之后一行的屏幕行。
	Bottom int
	// Left 是内容左侧的屏幕列。
	Left int
	// Width 是 transcript 占用的宽度。
	Width int
}

// ViewportWindow 返回视口窗口；没有视口时为 ok=false。
func ViewportWindow(geometry TranscriptGeometry) (TranscriptWindow, bool) {
	if geometry.Viewport == nil {
		return TranscriptWindow{}, false
	}
	bx, by, bw, bh := geometry.Viewport.BoundingBox()
	return TranscriptWindow{Top: by, Bottom: by + bh, Left: bx, Width: bw}, true
}

// CellAtScreen 返回屏幕位置下方的内容单元格。
// 位置不在 transcript 内（下方 dock 或行旁空隙）时 ok=false。
// 两个参数都是从 0 开始的屏幕坐标。
//
// 内容盒已被滚动偏移平移，它的布局盒本身带有屏幕行到对话行的映射，
// 这里不读取滚动位置，因此不会过期。
func CellAtScreen(geometry TranscriptGeometry, screenRow, screenColumn int) (Cell, bool) {
	if geometry.Content == nil {
		return Cell{}, false
	}
	view, ok := ViewportWindow(geometry)
	if !ok {
		return Cell{}, false
	}
	if screenRow < view.Top || screenRow >= view.Bottom {
		return Cell{}, false
	}
	col := screenColumn - view.Left
	if col < 0 || col >= view.Width {
		return Cell{}, false
	}
	_, contentY, _, _ := geometry.Content.BoundingBox()
	return Cell{Row: float64(screenRow - contentY), Col: float64(col)}, true
}

// ClampedCell 返回拖出视口的拖动仍指向的单元格，拉回最前或最后可见行。
// 这让视图在指针已无处可去的屏幕边缘继续滚动时，选区仍能增长。
func ClampedCell(geometry TranscriptGeometry, screenRow, screenColumn int) (Cell, bool) {
	if geometry.Content == nil {
		return Cell{}, false
	}
	view, ok := ViewportWindow(geometry)
	if !ok || view.Bottom <= view.Top || view.Width <= 0 {
		return Cell{}, false
	}
	// 先在屏幕坐标上夹取：指针指定的行就是窗口的第一或最后一行，
	// 不论滚动偏移把它映射到哪一行。
	onScreen := minInt(view.Bottom-1, maxInt(view.Top, screenRow))
	_, contentY, _, _ := geometry.Content.BoundingBox()
	row := onScreen - contentY
	col := minInt(view.Width-1, maxInt(0, screenColumn-view.Left))
	return Cell{Row: float64(row), Col: float64(col)}, true
}

// IsInsideViewport 报告屏幕行是否在视口内。
func IsInsideViewport(geometry TranscriptGeometry, screenRow int) bool {
	view, ok := ViewportWindow(geometry)
	if !ok {
		return false
	}
	return screenRow >= view.Top && screenRow < view.Bottom
}

// findTextNode 在子树里按布局盒命中文本节点。
// 命中坐标是相对内容盒的局部坐标；落在行内左侧留白上时取该行第一个文本节点，
// 偏移夹到文本边界（Ink 的 hitTest 对 padding 也返回行内文本位置）。
func findTextNode(node *DOMElement, col, row int) *DOMElement {
	if node == nil {
		return nil
	}
	if len(node.Children) == 0 {
		if node.Text == "" || row < node.Y || row >= node.Y+node.Height {
			return nil
		}
		return node
	}
	var rowMatch *DOMElement
	for _, child := range node.Children {
		found := findTextNode(child, col, row)
		if found == nil {
			continue
		}
		if col >= found.X && col < found.X+found.Width {
			return found
		}
		if rowMatch == nil {
			rowMatch = found
		}
	}
	return rowMatch
}

// TextAtCell 返回单元格处的文本位置；该单元格没有文本时 ok=false。
func TextAtCell(geometry TranscriptGeometry, cell Cell) (TextPoint, bool) {
	if geometry.Content == nil {
		return TextPoint{}, false
	}
	col := int(cell.Col)
	row := int(cell.Row)
	node := findTextNode(geometry.Content, col, row)
	if node == nil {
		return TextPoint{}, false
	}
	offset := col - node.X
	if offset < 0 {
		offset = 0
	}
	if length := len([]rune(node.Text)); offset > length {
		offset = length
	}
	return TextPoint{Node: node, Offset: offset}, true
}

// ComparePoints 按文档位置比较两个文本点。
func ComparePoints(a TextPoint, b TextPoint) int {
	if a.Node != b.Node {
		if a.Node.Order < b.Node.Order {
			return -1
		}
		if a.Node.Order > b.Node.Order {
			return 1
		}
	}
	if a.Offset < b.Offset {
		return -1
	}
	if a.Offset > b.Offset {
		return 1
	}
	return 0
}

// InkSelection 保存一个文本选区。
type InkSelection struct {
	root        *DOMElement
	hasRange    bool
	startNode   *DOMElement
	startOffset int
	endNode     *DOMElement
	endOffset   int
}

// RemoveAllRanges 清空选区。
func (s *InkSelection) RemoveAllRanges() {
	s.hasRange = false
	s.startNode = nil
	s.endNode = nil
	s.startOffset = 0
	s.endOffset = 0
}

// AddRange 设置选区范围。
func (s *InkSelection) AddRange(startNode *DOMElement, startOffset int, endNode *DOMElement, endOffset int) {
	s.hasRange = true
	s.startNode = startNode
	s.startOffset = startOffset
	s.endNode = endNode
	s.endOffset = endOffset
}

// IsCollapsed 报告选区是否为空。
func (s *InkSelection) IsCollapsed() bool {
	if !s.hasRange {
		return true
	}
	return s.startNode == s.endNode && s.startOffset == s.endOffset
}

// collectTextNodes 按文档顺序收集子树里的文本节点。
func collectTextNodes(node *DOMElement, out *[]*DOMElement) {
	if node == nil {
		return
	}
	if len(node.Children) == 0 {
		if node.Text != "" {
			*out = append(*out, node)
		}
		return
	}
	for _, child := range node.Children {
		collectTextNodes(child, out)
	}
}

// String 返回选区文本：跨文本节点时以换行连接。
func (s *InkSelection) String() string {
	if !s.hasRange || s.startNode == nil || s.endNode == nil {
		return ""
	}
	startNode, startOffset := s.startNode, s.startOffset
	endNode, endOffset := s.endNode, s.endOffset
	if ComparePoints(TextPoint{startNode, startOffset}, TextPoint{endNode, endOffset}) > 0 {
		startNode, endNode = endNode, startNode
		startOffset, endOffset = endOffset, startOffset
	}
	var nodes []*DOMElement
	collectTextNodes(s.root, &nodes)
	var parts []string
	started := false
	for _, node := range nodes {
		if !started {
			if node != startNode {
				continue
			}
			started = true
		}
		runes := []rune(node.Text)
		from := 0
		to := len(runes)
		if node == startNode {
			from = startOffset
		}
		if node == endNode {
			to = endOffset
		}
		if from < 0 {
			from = 0
		}
		if to > len(runes) {
			to = len(runes)
		}
		if to < from {
			to = from
		}
		parts = append(parts, string(runes[from:to]))
		if node == endNode {
			break
		}
	}
	return strings.Join(parts, "\n")
}

// setRoot 记录选区所属的内容树，用于按文档顺序收集选区文本。
func (s *InkSelection) setRoot(root *DOMElement) {
	s.root = root
}

// ApplyCellRange 把单元格范围交给选区，按文档位置排序，
// 因此反向拖动与同向拖动选中相同文本。任一端没有文本时返回 false 并保留原选区。
func ApplyCellRange(selection *InkSelection, geometry TranscriptGeometry, a, b Cell) bool {
	first, okFirst := TextAtCell(geometry, a)
	second, okSecond := TextAtCell(geometry, b)
	if !okFirst || !okSecond {
		return false
	}
	selection.RemoveAllRanges()
	selection.setRoot(geometry.Content)
	if ComparePoints(first, second) <= 0 {
		selection.AddRange(first.Node, first.Offset, second.Node, second.Offset)
	} else {
		selection.AddRange(second.Node, second.Offset, first.Node, first.Offset)
	}
	return true
}

// ClearInkSelection 清空选区。
func ClearInkSelection(selection *InkSelection) {
	selection.RemoveAllRanges()
}

// HasInkSelection 报告是否存在非空选区。
func HasInkSelection(selection *InkSelection) bool {
	return !selection.IsCollapsed() && selection.String() != ""
}

// SelectedText 返回选区文本。
func SelectedText(selection *InkSelection) string {
	return selection.String()
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
