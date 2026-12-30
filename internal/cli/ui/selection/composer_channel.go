// Composer 选区通道：全局鼠标钩子通过它操作 composer 的文本缓冲与选区，
// 视口无需知道缓冲的内部结构。
//
// 来源：extensions/cli/src/ui/selection/composerChannel.ts
package selection

import "sync"

// ComposerSelectionChannel 是 composer 向全局鼠标钩子暴露的选区接口。
type ComposerSelectionChannel interface {
	HitTest(row, col int) bool
	// HandleMouse 处理 composer 内的左键按下、拖动或松开。
	// 事件类型与 TS 的 MouseEvent 对齐，Go 侧以 any 传递避免循环依赖。
	HandleMouse(event any) bool
	HasSelection() bool
	HasText() bool
	CopySelection()
	SelectAll()
	PasteClipboard()
	ClearSelection()
}

var (
	activeChannelMu sync.RWMutex
	activeChannel   ComposerSelectionChannel
)

// SetComposerSelectionChannel 注册当前活动的 composer 通道，返回注销函数。
func SetComposerSelectionChannel(channel ComposerSelectionChannel) func() {
	activeChannelMu.Lock()
	activeChannel = channel
	activeChannelMu.Unlock()
	return func() {
		activeChannelMu.Lock()
		if activeChannel == channel {
			activeChannel = nil
		}
		activeChannelMu.Unlock()
	}
}

// GetComposerSelectionChannel 返回当前活动的 composer 通道，未注册时为 nil。
func GetComposerSelectionChannel() ComposerSelectionChannel {
	activeChannelMu.RLock()
	defer activeChannelMu.RUnlock()
	return activeChannel
}
