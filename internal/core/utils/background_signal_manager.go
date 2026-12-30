// 通知运行中的终端命令转入后台的事件管理器。
//
// 来源：core/utils/backgroundSignalManager.ts
package utils

// BackgroundSignalManager 在收到后台请求时触发 "backgroundRequested" 事件。
type BackgroundSignalManager struct {
	*EventEmitter
}

// NewBackgroundSignalManager 创建事件管理器。
func NewBackgroundSignalManager() *BackgroundSignalManager {
	return &BackgroundSignalManager{EventEmitter: NewEventEmitter()}
}

// SignalBackground 触发 "backgroundRequested"。
func (m *BackgroundSignalManager) SignalBackground() {
	m.Emit("backgroundRequested")
}

// BackgroundSignal 是进程级单例（对应 TS 的 backgroundSignalManager）。
var BackgroundSignal = NewBackgroundSignalManager()
