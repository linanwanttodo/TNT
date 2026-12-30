// 让 ref 指向的盒子可点击；处理函数通过可变引用读取，注册一次的区域
// 不必每次渲染都重新注册。
//
// 来源：extensions/cli/src/ui/hooks/useClickRegion.ts
package hooks

import "github.com/linanwanttodo/TNT/internal/cli/ui/utils"

// UseClickRegion 注册点击区域，返回注销函数。
func UseClickRegion(getNode func() utils.ClickNode, onClick func(relativeX, relativeY int)) func() {
	handler := onClick
	return utils.RegisterClickRegion(getNode, func(relativeX, relativeY int) {
		handler(relativeX, relativeY)
	})
}
