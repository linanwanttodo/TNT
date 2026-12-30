// 闪烁相位：Claude Code 的工具点每 600ms 交替一次。相位按经过时间推导
// 而不是翻转开关，共享同一时钟的点阵才知道自己画的是哪一帧。
//
// 来源：extensions/cli/src/ui/hooks/useBlink.ts
package hooks

import (
	"sync"
	"time"
)

// BlinkIntervalMs 是 Claude Code 工具点的闪烁间隔（600 毫秒）。
const BlinkIntervalMs = 600

// BlinkVisibleAt 返回给定经过时间下的闪烁相位：第一个间隔可见、第二个隐藏，
// 依此类推。intervalMs 省略时用 BlinkIntervalMs；间隔 <= 0 恒可见。
func BlinkVisibleAt(elapsedMs int64, intervalMs ...int64) bool {
	interval := int64(BlinkIntervalMs)
	if len(intervalMs) > 0 {
		interval = intervalMs[0]
	}
	if interval <= 0 {
		return true
	}
	elapsed := elapsedMs
	if elapsed < 0 {
		elapsed = 0
	}
	return (elapsed/interval)%2 == 0
}

// BlinkState 是 Go 版的 useBlink：按间隔累加经过时间并给出可见相位。
// 禁用时恒可见，已结束的调用不会显示空洞。
type BlinkState struct {
	mu         sync.Mutex
	enabled    bool
	intervalMs int64
	elapsedMs  int64
	ticker     *time.Ticker
	stopCh     chan struct{}
}

// NewBlinkState 创建闪烁状态，默认禁用。
func NewBlinkState() *BlinkState {
	return &BlinkState{intervalMs: BlinkIntervalMs}
}

// SetEnabled 更新启用状态；从禁用切到启用时重置计时并启动计时器，
// 对应 TS useEffect 里 setElapsedMs(0) 与 [enabled, intervalMs] 依赖。
func (b *BlinkState) SetEnabled(enabled bool, intervalMs ...int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	nextInterval := b.intervalMs
	if len(intervalMs) > 0 {
		nextInterval = intervalMs[0]
	}
	if b.enabled == enabled && b.intervalMs == nextInterval {
		return
	}
	b.enabled = enabled
	b.intervalMs = nextInterval
	b.elapsedMs = 0
	b.stopTickerLocked()
	if enabled && nextInterval > 0 {
		b.ticker = time.NewTicker(time.Duration(nextInterval) * time.Millisecond)
		b.stopCh = make(chan struct{})
		ticker := b.ticker
		stopCh := b.stopCh
		go func() {
			for {
				select {
				case <-stopCh:
					return
				case <-ticker.C:
					b.mu.Lock()
					b.elapsedMs += nextInterval
					b.mu.Unlock()
				}
			}
		}()
	}
}

// Stop 停止计时器（对应组件卸载清理）。
func (b *BlinkState) Stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stopTickerLocked()
}

func (b *BlinkState) stopTickerLocked() {
	if b.ticker != nil {
		b.ticker.Stop()
		b.ticker = nil
	}
	if b.stopCh != nil {
		close(b.stopCh)
		b.stopCh = nil
	}
}

// Visible 返回当前是否处于可见帧。
func (b *BlinkState) Visible() bool {
	b.mu.Lock()
	enabled := b.enabled
	elapsed := b.elapsedMs
	interval := b.intervalMs
	b.mu.Unlock()
	if !enabled {
		return true
	}
	return BlinkVisibleAt(elapsed, interval)
}

// UseBlink 是 useBlink 的直接对应：enabled 为假时恒可见。
func UseBlink(enabled bool, intervalMs ...int64) *BlinkState {
	state := NewBlinkState()
	state.SetEnabled(enabled, intervalMs...)
	return state
}
