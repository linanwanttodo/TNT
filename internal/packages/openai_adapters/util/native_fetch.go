// 本文件：保持原生 fetch 行为的占位实现。
//
// TS 版需要在模块加载时保存 globalThis.fetch 并在回调期间临时恢复，以免
// Vercel AI SDK 污染全局 fetch 后破坏 GoogleGenAI 的流处理。Go 的 http.Client
// 没有全局可替换的 fetch，故这里只保留同名直通包装。
// 来源：packages/openai-adapters/src/util/nativeFetch.ts
package util

// WithNativeFetch 在回调期间“使用原生 fetch”。Go 无全局 fetch 污染，
// 直接执行回调。
func WithNativeFetch[T any](callback func() T) T {
	return callback()
}
