// 滚轮行数换算测试。
// 来源：extensions/cli/src/ui/utils/wheelScroll.test.ts
package utils

import "testing"

func TestWheelScrollAccelerator(t *testing.T) {
	t.Run("moves a fixed number of rows per event", func(t *testing.T) {
		wheel := NewWheelScrollAccelerator(WheelScrollFixed(3), true)

		if got := wheel.Next(1, 0); got != 3 {
			t.Fatalf("got %d, want 3", got)
		}
		if got := wheel.Next(1, 1); got != 3 {
			t.Fatalf("got %d, want 3", got)
		}
	})

	t.Run("keeps one row per notch when the terminal accelerates the wheel", func(t *testing.T) {
		wheel := NewWheelScrollAccelerator(WheelScrollAuto(), false)

		if got := wheel.Next(1, 0); got != 1 {
			t.Fatalf("got %d, want 1", got)
		}
		if got := wheel.Next(1, 20); got != 1 {
			t.Fatalf("got %d, want 1", got)
		}
		if got := wheel.Next(1, 40); got != 1 {
			t.Fatalf("got %d, want 1", got)
		}
	})

	t.Run("moves one row for an isolated notch and accelerates a fast spin", func(t *testing.T) {
		wheel := NewWheelScrollAccelerator(WheelScrollAuto(), true)

		if got := wheel.Next(1, 0); got != 1 {
			t.Fatalf("got %d, want 1", got)
		}
		// 100ms 的间隔映射为一行，刻意滚动一格仍然精确。
		if got := wheel.Next(1, 100); got != 1 {
			t.Fatalf("got %d, want 1", got)
		}

		fast := 0
		for timeMs := 120.0; timeMs <= 200; timeMs += 20 {
			fast = wheel.Next(1, timeMs)
		}
		if fast <= 1 {
			t.Fatalf("fast spin = %d, want > 1", fast)
		}

		// 停顿结束手势，下一次滚动恢复精确。
		if got := wheel.Next(1, 1_200); got != 1 {
			t.Fatalf("after pause got %d, want 1", got)
		}
	})

	t.Run("does not accelerate a burst from one physical notch", func(t *testing.T) {
		wheel := NewWheelScrollAccelerator(WheelScrollAuto(), true)

		if got := wheel.Next(1, 0); got != 1 {
			t.Fatalf("got %d, want 1", got)
		}
		if got := wheel.Next(1, 4); got != 1 {
			t.Fatalf("got %d, want 1", got)
		}
		if got := wheel.Next(1, 8); got != 1 {
			t.Fatalf("got %d, want 1", got)
		}
	})

	t.Run("resets acceleration when the direction changes", func(t *testing.T) {
		wheel := NewWheelScrollAccelerator(WheelScrollAuto(), true)

		wheel.Next(1, 0)
		if got := wheel.Next(1, 20); got <= 1 {
			t.Fatalf("got %d, want > 1", got)
		}
		if got := wheel.Next(-1, 40); got != 1 {
			t.Fatalf("direction change got %d, want 1", got)
		}
	})

	t.Run("caps the accelerated rows so one event cannot jump a screen", func(t *testing.T) {
		wheel := NewWheelScrollAccelerator(WheelScrollAuto(), true)

		wheel.Next(1, 0)
		for index := 1; index <= 20; index++ {
			if got := wheel.Next(1, float64(index*6)); got > 6 {
				t.Fatalf("index %d rows = %d, want <= 6", index, got)
			}
		}
	})
}
