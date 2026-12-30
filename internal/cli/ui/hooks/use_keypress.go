// 订阅 stdin 按键的 hook：只在活动时订阅，退订时把订阅还给 KeypressContext。
// TS 版用 ref 指向最新回调以避开每次渲染重订阅；Go 无渲染周期，回调直接交给闭包即可。
//
// 来源：extensions/cli/src/ui/hooks/useKeypress.ts
package hooks

import "github.com/linanwanttodo/TNT/internal/cli/ui/contexts"

// Key 是 useKeypress 的按键对象（与 contexts.Key 一一对应）。
type Key = contexts.Key

// UseKeypress 在 isActive 时把 onKeypress 以 priority 订阅到按键总线，返回退订函数；
// 不活动时返回空操作。priority 省略时按普通优先级。
func UseKeypress(
	keypress *contexts.KeypressContext,
	onKeypress contexts.KeypressHandler,
	isActive bool,
	priority ...contexts.KeypressPriority,
) func() {
	if !isActive || keypress == nil || onKeypress == nil {
		return func() {}
	}
	p := contexts.PriorityNormal
	if len(priority) > 0 {
		p = priority[0]
	}
	return keypress.Subscribe(onKeypress, p)
}
