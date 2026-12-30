// 已结束的 reasoning 行是否展开全文的全局视图偏好。
//
// Whether finished reasoning rows show their full text.
//
// This is a view preference rather than a property of a message: the same
// stored turn can be read collapsed or expanded. Finished blocks start folded;
// a live block is opened by its `isStreaming` flag until the round ends.
// Keeping it outside the message means the transcript does not have to be
// rewritten to change the view.
//
// 来源：extensions/cli/src/ui/reasoningFold.ts
package ui

import "sync"

var (
	reasoningFoldMu    sync.Mutex
	reasoningExpand    bool
	reasoningListeners = map[int]func(){}
	reasoningNextID    int
)

func emitReasoningChange() {
	reasoningFoldMu.Lock()
	listeners := make([]func(), 0, len(reasoningListeners))
	for _, listener := range reasoningListeners {
		listeners = append(listeners, listener)
	}
	reasoningFoldMu.Unlock()
	for _, listener := range listeners {
		listener()
	}
}

// IsReasoningExpanded 返回已结束的 reasoning 是否展开。
func IsReasoningExpanded() bool {
	reasoningFoldMu.Lock()
	defer reasoningFoldMu.Unlock()
	return reasoningExpand
}

// ToggleReasoningExpanded 切换展开状态并通知订阅者。
func ToggleReasoningExpanded() {
	reasoningFoldMu.Lock()
	reasoningExpand = !reasoningExpand
	reasoningFoldMu.Unlock()
	emitReasoningChange()
}

// ResetReasoningFold 把展开状态复原为折叠并通知订阅者。
func ResetReasoningFold() {
	reasoningFoldMu.Lock()
	reasoningExpand = false
	reasoningFoldMu.Unlock()
	emitReasoningChange()
}

// SubscribeReasoningExpanded 订阅状态变化，返回取消订阅函数（对应 TS 的 useSyncExternalStore 订阅）。
func SubscribeReasoningExpanded(listener func()) func() {
	reasoningFoldMu.Lock()
	id := reasoningNextID
	reasoningNextID++
	reasoningListeners[id] = listener
	reasoningFoldMu.Unlock()
	return func() {
		reasoningFoldMu.Lock()
		delete(reasoningListeners, id)
		reasoningFoldMu.Unlock()
	}
}
