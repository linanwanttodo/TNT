// 把一帧内的一串滚轮事件合并成一次滚动，避免为读者看不到的行重复重绘。
// 来源：extensions/cli/src/ui/utils/wheelFrameBatch.ts
package utils

import (
	"sync"
	"time"
)

// WheelFrameBatch 合并 burst 内的滚轮增量，在帧窗口结束时一次性应用净增量。
//
// 合并的是增量和，撞到顶部/底部夹取时与逐个应用略有差异，
// 但差异不超过一次 burst 的宽度，在帧节奏下不可见。
type WheelFrameBatch struct {
	apply   func(rows int)
	frameMs int

	mu          sync.Mutex
	pendingRows int
	timer       *time.Timer
}

// NewWheelFrameBatch 创建批处理器；frameMs 省略时默认 16ms（约一帧）。
func NewWheelFrameBatch(apply func(rows int), frameMs ...int) *WheelFrameBatch {
	ms := 16
	if len(frameMs) > 0 {
		ms = frameMs[0]
	}
	return &WheelFrameBatch{apply: apply, frameMs: ms}
}

// Add 累加一次滚轮事件的行数并安排帧刷新；0 直接忽略。
func (b *WheelFrameBatch) Add(rows int) {
	if rows == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pendingRows += rows
	if b.timer == nil {
		b.timer = time.AfterFunc(time.Duration(b.frameMs)*time.Millisecond, b.Flush)
	}
}

// Flush 立即应用待处理增量；没有待处理增量时为空操作。
func (b *WheelFrameBatch) Flush() {
	b.mu.Lock()
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	rows := b.pendingRows
	b.pendingRows = 0
	b.mu.Unlock()

	if rows != 0 {
		b.apply(rows)
	}
}

// Dispose 丢弃待处理增量且不应用。
func (b *WheelFrameBatch) Dispose() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	b.pendingRows = 0
}
