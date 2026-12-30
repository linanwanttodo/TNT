// 待办面板（composer 上方）是显示全部行还是只显示标题栏的全局视图偏好。
//
// Whether the todo panel above the composer shows its rows or only the header.
//
// The same view-preference pattern as the tool-output fold (ctrl+o): one key
// owns the state, a finished plan reads collapsed or expanded without
// rewriting anything, and the panel itself stays mounted.
//
// 来源：extensions/cli/src/ui/todoFold.ts
package ui

import "sync"

var (
	todoFoldMu       sync.Mutex
	todoExpanded     = true
	todoListeners    = map[int]func(){}
	todoNextListener int
)

func emitTodoFoldChange() {
	todoFoldMu.Lock()
	listeners := make([]func(), 0, len(todoListeners))
	for _, listener := range todoListeners {
		listeners = append(listeners, listener)
	}
	todoFoldMu.Unlock()
	for _, listener := range listeners {
		listener()
	}
}

// IsTodoExpanded 返回待办面板当前是否展开（对应 TS 的 isTodoExpanded）。
func IsTodoExpanded() bool {
	todoFoldMu.Lock()
	defer todoFoldMu.Unlock()
	return todoExpanded
}

// ToggleTodoExpanded 切换展开状态并通知订阅者（对应 TS 的 toggleTodoExpanded）。
func ToggleTodoExpanded() {
	todoFoldMu.Lock()
	todoExpanded = !todoExpanded
	todoFoldMu.Unlock()
	emitTodoFoldChange()
}

// SubscribeTodoExpanded 订阅状态变化，返回取消订阅函数。
// Go 侧没有 useSyncExternalStore，渲染方用它在状态变化时重绘。
func SubscribeTodoExpanded(listener func()) func() {
	todoFoldMu.Lock()
	id := todoNextListener
	todoNextListener++
	todoListeners[id] = listener
	todoFoldMu.Unlock()
	return func() {
		todoFoldMu.Lock()
		delete(todoListeners, id)
		todoFoldMu.Unlock()
	}
}
