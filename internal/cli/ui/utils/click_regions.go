// Ink 组件的鼠标命中测试：组件注册布局节点，点击按屏幕行列派发给最内层区域。
//
// Go 版 Ink 等价于 Bubble Tea，没有 DOM/yoga 节点，因此以坐标盒子接口承载。
//
// 来源：extensions/cli/src/ui/utils/clickRegions.ts
package utils

import "math"

// ClickNode 是可被点击区域包裹的布局节点。
type ClickNode interface {
	// AbsolutePosition 返回节点左上角在整帧中的绝对坐标（行、列）。
	AbsolutePosition() (top int, left int)
	// Size 返回节点的行列尺寸。
	Size() (width int, height int)
}

// LayoutBox 是 ClickNode 的最简实现（相对父节点偏移）。
type LayoutBox struct {
	Parent ClickNode
	Top    int
	Left   int
	Width  int
	Height int
}

func (b *LayoutBox) AbsolutePosition() (int, int) {
	top, left := b.Top, b.Left
	if b.Parent != nil {
		parentTop, parentLeft := b.Parent.AbsolutePosition()
		top += parentTop
		left += parentLeft
	}
	return top, left
}

func (b *LayoutBox) Size() (int, int) { return b.Width, b.Height }

// ClickRegion 是一条已注册的点击区域。
type ClickRegion struct {
	ID      int
	GetNode func() ClickNode
	// OnClick 收到相对区域左上角的 (x, y) 单元格坐标。
	OnClick func(relativeX int, relativeY int)
}

var (
	clickRegions = map[int]*ClickRegion{}
	nextClickID  = 1
)

// AbsolutePosition 计算节点在整帧中的绝对布局坐标。
func AbsolutePosition(node ClickNode) (top int, left int) {
	if node == nil {
		return 0, 0
	}
	return node.AbsolutePosition()
}

// RegisterClickRegion 注册点击处理函数，返回取消注册函数。
func RegisterClickRegion(getNode func() ClickNode, onClick func(relativeX int, relativeY int)) func() {
	id := nextClickID
	nextClickID++
	clickRegions[id] = &ClickRegion{ID: id, GetNode: getNode, OnClick: onClick}
	return func() {
		delete(clickRegions, id)
	}
}

// DispatchClick 在 1 起始的终端行列坐标派发左键点击。
// 命中时返回 true；最内层（top 最大，其次后注册）优先，平级时后注册覆盖。
func DispatchClick(row int, col int) bool {
	y := row - 1
	x := col - 1
	var winner *ClickRegion
	winnerTop := math.Inf(-1)
	winnerLeft := 0
	winnerTop2 := 0

	for _, region := range clickRegions {
		node := region.GetNode()
		if node == nil {
			continue
		}
		top, left := AbsolutePosition(node)
		width, height := node.Size()
		if y < top || y >= top+height || x < left || x >= left+width {
			continue
		}
		if float64(top) >= winnerTop {
			winner = region
			winnerTop = float64(top)
			winnerLeft = left
			winnerTop2 = top
		}
	}
	if winner == nil {
		return false
	}
	winner.OnClick(x-winnerLeft, y-winnerTop2)
	return true
}

// ClearClickRegions 清空全部注册（测试之间使用）。
func ClearClickRegions() {
	clickRegions = map[int]*ClickRegion{}
}
