// SaveReindexDebouncer 测试。
// 来源：core/indexing/saveDebounce.vitest.ts
package indexing

import (
	"sync/atomic"
	"testing"
	"time"

	coretest "github.com/linanwanttodo/TNT/internal/core/test"
)

func TestSaveReindexDebouncerCoalescesRepeatedSaves(t *testing.T) {
	debouncer := NewSaveReindexDebouncer(80 * time.Millisecond)
	var runs int32
	schedule := func() { debouncer.Schedule("file:///a.ts", func() error { atomic.AddInt32(&runs, 1); return nil }) }
	schedule()
	time.Sleep(30 * time.Millisecond)
	schedule()
	// 合并窗口内不应触发；用很大的时间余量确认没有提前执行。
	time.Sleep(20 * time.Millisecond)
	if atomic.LoadInt32(&runs) != 0 {
		t.Fatal("run fired before debounce window elapsed")
	}
	coretest.WaitFor(t, 5*time.Second, "防抖回调执行一次", func() bool {
		return atomic.LoadInt32(&runs) == 1 && debouncer.PendingCount() == 0
	})
}

func TestSaveReindexDebouncerRunsOnlyLatest(t *testing.T) {
	debouncer := NewSaveReindexDebouncer(40 * time.Millisecond)
	var first, second int32
	debouncer.Schedule("file:///a.ts", func() error { atomic.AddInt32(&first, 1); return nil })
	debouncer.Schedule("file:///a.ts", func() error { atomic.AddInt32(&second, 1); return nil })
	coretest.WaitFor(t, 5*time.Second, "只执行最后一次调度", func() bool {
		return atomic.LoadInt32(&second) == 1
	})
	if atomic.LoadInt32(&first) != 0 {
		t.Fatal("first function must not run")
	}
}

func TestSaveReindexDebouncerDifferentFilesAndCancel(t *testing.T) {
	debouncer := NewSaveReindexDebouncer(40 * time.Millisecond)
	var a, b int32
	debouncer.Schedule("file:///a.ts", func() error { atomic.AddInt32(&a, 1); return nil })
	debouncer.Schedule("file:///b.ts", func() error { atomic.AddInt32(&b, 1); return nil })
	debouncer.Cancel("file:///a.ts")
	coretest.WaitFor(t, 5*time.Second, "b 的回调执行", func() bool {
		return atomic.LoadInt32(&b) == 1
	})
	if atomic.LoadInt32(&a) != 0 {
		t.Fatal("cancelled function ran")
	}
}
