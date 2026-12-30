// 把渲染中的 transcript 拆成“可一次性打印的已稳定部分”和“仍在变化的尾部”。
// 来源：extensions/cli/src/ui/utils/transcriptSegments.ts
package utils

// TranscriptSegments 是拆分后的两段：settled 已停止变化，live 仍在流式更新。
type TranscriptSegments[T any] struct {
	Settled []T
	Live    []T
}

// SplitTranscriptSegments 把末尾 liveItemCount 项留在 live，其余归入 settled。
// 窗口被夹在 [0, len(items)]，负数等价于 0。
func SplitTranscriptSegments[T any](items []T, liveItemCount int) TranscriptSegments[T] {
	liveCount := liveItemCount
	if liveCount < 0 {
		liveCount = 0
	}
	if liveCount > len(items) {
		liveCount = len(items)
	}
	settledCount := len(items) - liveCount

	settled := append([]T{}, items[:settledCount]...)
	live := append([]T{}, items[settledCount:]...)
	return TranscriptSegments[T]{Settled: settled, Live: live}
}
