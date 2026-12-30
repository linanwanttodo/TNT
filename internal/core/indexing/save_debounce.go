// 保存触发重建索引的防抖：同一 URI 在窗口内重复调度只运行最后一次。
// 来源：core/indexing/saveDebounce.ts
package indexing

import (
	"fmt"
	"os"
	"sync"
	"time"
)

// SAVE_REINDEX_DEBOUNCE_MS 是默认防抖窗口（毫秒）。
const SAVE_REINDEX_DEBOUNCE_MS = 800

// SaveReindexDebouncer 按 URI 合并保存触发的重建任务。
type SaveReindexDebouncer struct {
	delayMs time.Duration
	mu      sync.Mutex
	timers  map[string]*time.Timer
}

// NewSaveReindexDebouncer 创建防抖器；delayMs<=0 时使用默认 800ms。
func NewSaveReindexDebouncer(delayMs ...time.Duration) *SaveReindexDebouncer {
	delay := time.Duration(SAVE_REINDEX_DEBOUNCE_MS) * time.Millisecond
	if len(delayMs) > 0 && delayMs[0] > 0 {
		delay = delayMs[0]
	}
	return &SaveReindexDebouncer{delayMs: delay, timers: map[string]*time.Timer{}}
}

// Schedule 为 uri 安排一次延迟运行；已有计时器会先取消。
func (d *SaveReindexDebouncer) Schedule(uri string, run func() error) {
	d.mu.Lock()
	if existing, ok := d.timers[uri]; ok {
		existing.Stop()
	}
	timer := time.AfterFunc(d.delayMs, func() {
		d.mu.Lock()
		delete(d.timers, uri)
		d.mu.Unlock()
		if err := run(); err != nil {
			fmt.Fprintf(os.Stderr, "Scheduled indexing for %s failed: %v\n", uri, err)
		}
	})
	d.timers[uri] = timer
	d.mu.Unlock()
}

// Cancel 取消 uri 的待执行任务。
func (d *SaveReindexDebouncer) Cancel(uri string) {
	d.mu.Lock()
	if existing, ok := d.timers[uri]; ok {
		existing.Stop()
		delete(d.timers, uri)
	}
	d.mu.Unlock()
}

// PendingCount 返回待执行任务数。
func (d *SaveReindexDebouncer) PendingCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.timers)
}
