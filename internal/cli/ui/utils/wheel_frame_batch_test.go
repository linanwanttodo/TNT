// 滚轮帧批处理测试。
// 来源：extensions/cli/src/ui/utils/wheelFrameBatch.test.ts
package utils

import (
	"reflect"
	"testing"
	"time"
)

func TestWheelFrameBatch(t *testing.T) {
	// TS 用 fake timers；Go 侧用 10ms 帧窗口 + 真实等待（窗口结束时间由睡眠覆盖）。
	newBatch := func(applied *[]int) *WheelFrameBatch {
		return NewWheelFrameBatch(func(rows int) { *applied = append(*applied, rows) }, 10)
	}

	t.Run("applies one burst of events as a single net delta", func(t *testing.T) {
		applied := []int{}
		batch := newBatch(&applied)

		batch.Add(-3)
		batch.Add(-4)
		batch.Add(-2)
		// 帧窗口结束后由定时器统一应用，轮询等到结果。
		deadline := time.Now().Add(2 * time.Second)
		for len(applied) == 0 && time.Now().Before(deadline) {
			time.Sleep(2 * time.Millisecond)
		}
		if want := []int{-9}; !reflect.DeepEqual(applied, want) {
			t.Fatalf("applied = %v, want %v", applied, want)
		}
	})

	t.Run("starts a new frame after the window closes", func(t *testing.T) {
		applied := []int{}
		batch := newBatch(&applied)

		batch.Add(-3)
		deadline := time.Now().Add(2 * time.Second)
		for len(applied) == 0 && time.Now().Before(deadline) {
			time.Sleep(2 * time.Millisecond)
		}
		batch.Add(5)
		for len(applied) < 2 && time.Now().Before(deadline) {
			time.Sleep(2 * time.Millisecond)
		}

		if want := []int{-3, 5}; !reflect.DeepEqual(applied, want) {
			t.Fatalf("applied = %v, want %v", applied, want)
		}
	})

	t.Run("ignores zero deltas", func(t *testing.T) {
		// TS 还测了 Number.NaN；Go 的 Add 以 int 计行数，不存在非有限值。
		applied := []int{}
		batch := newBatch(&applied)

		batch.Add(0)
		time.Sleep(30 * time.Millisecond)

		if len(applied) != 0 {
			t.Fatalf("applied = %v, want none", applied)
		}
	})

	t.Run("flush() applies immediately and keeps later events batching", func(t *testing.T) {
		applied := []int{}
		batch := newBatch(&applied)

		batch.Add(-2)
		batch.Flush()
		if want := []int{-2}; !reflect.DeepEqual(applied, want) {
			t.Fatalf("applied = %v, want %v", applied, want)
		}

		batch.Add(1)
		batch.Dispose()
		time.Sleep(40 * time.Millisecond)
		if want := []int{-2}; !reflect.DeepEqual(applied, want) {
			t.Fatalf("applied = %v, want %v", applied, want)
		}
	})

	t.Run("dispose drops the pending delta", func(t *testing.T) {
		applied := []int{}
		batch := newBatch(&applied)

		batch.Add(7)
		batch.Dispose()
		time.Sleep(40 * time.Millisecond)

		if len(applied) != 0 {
			t.Fatalf("applied = %v, want none", applied)
		}
	})
}
