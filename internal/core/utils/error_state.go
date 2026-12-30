// 跟踪 CLI 执行期间是否出现过未处理错误，供 gracefulExit 决定退出码。
// 单独成文件，避免 index 与 exit 之间循环依赖。
//
// 来源：core/utils/errorState.ts
package utils

import "sync/atomic"

var hasUnhandledError atomic.Bool

// MarkUnhandledError 标记出现过未处理错误（由全局错误处理器调用）。
func MarkUnhandledError() {
	hasUnhandledError.Store(true)
}

// HadUnhandledError 报告是否出现过未处理错误。
func HadUnhandledError() bool {
	return hasUnhandledError.Load()
}
