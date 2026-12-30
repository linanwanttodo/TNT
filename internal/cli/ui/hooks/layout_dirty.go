// 转录区高度变化的广播：某个组件改了自己的高度（例如折叠工具面板）时
// 不一定会重绘上层的 ScrollView。标记布局为脏即可让视口宿主再渲染一次，
// 对刚提交的布局重新测量。
//
// 来源：extensions/cli/src/ui/hooks/layoutDirty.ts
package hooks

import "sync"

var (
	layoutRevisionMu sync.Mutex
	layoutRevision   int
	layoutListeners  = map[int]func(){}
	layoutNextSubID  = 1
)

// MarkLayoutDirty 递增布局版本并通知所有订阅者。
func MarkLayoutDirty() {
	layoutRevisionMu.Lock()
	layoutRevision++
	listeners := make([]func(), 0, len(layoutListeners))
	for _, listener := range layoutListeners {
		listeners = append(listeners, listener)
	}
	layoutRevisionMu.Unlock()
	for _, listener := range listeners {
		listener()
	}
}

// SubscribeLayoutRevision 注册布局变化监听，返回退订函数（React 订阅的 Go 等价）。
func SubscribeLayoutRevision(listener func()) func() {
	layoutRevisionMu.Lock()
	id := layoutNextSubID
	layoutNextSubID++
	layoutListeners[id] = listener
	layoutRevisionMu.Unlock()
	return func() {
		layoutRevisionMu.Lock()
		delete(layoutListeners, id)
		layoutRevisionMu.Unlock()
	}
}

// UseLayoutRevision 返回当前布局版本；内层块高度变化会推进它。
func UseLayoutRevision() int {
	layoutRevisionMu.Lock()
	defer layoutRevisionMu.Unlock()
	return layoutRevision
}
