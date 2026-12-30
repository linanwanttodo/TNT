// SaveReindexDebouncer 测试。
// 来源：core/indexing/saveDebounce.vitest.ts
package indexing

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestSaveReindexDebouncerCoalescesRepeatedSaves(t *testing.T) {
	debouncer := NewSaveReindexDebouncer(80 * time.Millisecond)
	var runs int32
	schedule := func() { debouncer.Schedule("file:///a.ts", func() error { atomic.AddInt32(&runs, 1); return nil }) }
	schedule()
	time.Sleep(30 * time.Millisecond)
	schedule()
	time.Sleep(50 * time.Millisecond)
	if atomic.LoadInt32(&runs) != 0 {
		t.Fatal("run fired before debounce window elapsed")
	}
	time.Sleep(45 * time.Millisecond)
	if atomic.LoadInt32(&runs) != 1 {
		t.Fatalf("runs = %d, want 1", runs)
	}
	if debouncer.PendingCount() != 0 {
		t.Fatalf("pendingCount = %d, want 0", debouncer.PendingCount())
	}
}

func TestSaveReindexDebouncerRunsOnlyLatest(t *testing.T) {
	debouncer := NewSaveReindexDebouncer(40 * time.Millisecond)
	var first, second int32
	debouncer.Schedule("file:///a.ts", func() error { atomic.AddInt32(&first, 1); return nil })
	debouncer.Schedule("file:///a.ts", func() error { atomic.AddInt32(&second, 1); return nil })
	time.Sleep(90 * time.Millisecond)
	if atomic.LoadInt32(&first) != 0 {
		t.Fatal("first function must not run")
	}
	if atomic.LoadInt32(&second) != 1 {
		t.Fatalf("second runs = %d, want 1", second)
	}
}

func TestSaveReindexDebouncerDifferentFilesAndCancel(t *testing.T) {
	debouncer := NewSaveReindexDebouncer(40 * time.Millisecond)
	var a, b int32
	debouncer.Schedule("file:///a.ts", func() error { atomic.AddInt32(&a, 1); return nil })
	debouncer.Schedule("file:///b.ts", func() error { atomic.AddInt32(&b, 1); return nil })
	debouncer.Cancel("file:///a.ts")
	time.Sleep(90 * time.Millisecond)
	if atomic.LoadInt32(&a) != 0 {
		t.Fatal("cancelled function ran")
	}
	if atomic.LoadInt32(&b) != 1 {
		t.Fatalf("b runs = %d, want 1", b)
	}
}
