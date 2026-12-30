// 已结束的工具输出预览是否展开全文的全局视图偏好。
//
// Whether finished tool-output previews show their full text.
//
// The reference CLI owns this view preference on one key (ctrl+o) rather than
// on the mouse: the same stored turn can be read collapsed or expanded, and
// the transcript does not have to be rewritten to change the view. Finished
// blocks keep their own override; the global sets the default.
//
// 来源：extensions/cli/src/ui/toolOutputFold.ts
package ui

import "sync"

var (
	toolOutputFoldMu     sync.Mutex
	toolOutputExpanded   bool
	toolOutputListeners  = map[int]func(){}
	toolOutputNextListen int
)

func emitToolOutputFoldChange() {
	toolOutputFoldMu.Lock()
	listeners := make([]func(), 0, len(toolOutputListeners))
	for _, listener := range toolOutputListeners {
		listeners = append(listeners, listener)
	}
	toolOutputFoldMu.Unlock()
	for _, listener := range listeners {
		listener()
	}
}

// IsToolOutputExpanded 返回工具输出预览当前是否展开。
func IsToolOutputExpanded() bool {
	toolOutputFoldMu.Lock()
	defer toolOutputFoldMu.Unlock()
	return toolOutputExpanded
}

// ToggleToolOutputExpanded 切换展开状态并通知订阅者。
func ToggleToolOutputExpanded() {
	toolOutputFoldMu.Lock()
	toolOutputExpanded = !toolOutputExpanded
	toolOutputFoldMu.Unlock()
	emitToolOutputFoldChange()
}

// ResetToolOutputFold 把展开状态复原为折叠并通知订阅者。
func ResetToolOutputFold() {
	toolOutputFoldMu.Lock()
	toolOutputExpanded = false
	toolOutputFoldMu.Unlock()
	emitToolOutputFoldChange()
}

// SubscribeToolOutputExpanded 订阅状态变化，返回取消订阅函数。
func SubscribeToolOutputExpanded(listener func()) func() {
	toolOutputFoldMu.Lock()
	id := toolOutputNextListen
	toolOutputNextListen++
	toolOutputListeners[id] = listener
	toolOutputFoldMu.Unlock()
	return func() {
		toolOutputFoldMu.Lock()
		delete(toolOutputListeners, id)
		toolOutputFoldMu.Unlock()
	}
}
