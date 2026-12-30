// 流式渲染节流测试。
// 来源：extensions/cli/src/ui/utils/renderPacing.test.ts
package utils

import "testing"

func TestStreamRenderPacing(t *testing.T) {
	t.Cleanup(ResetRenderPacing)

	t.Run("keeps the base interval until there are enough content frames", func(t *testing.T) {
		SetStreamingRenderActive(true)
		RecordRenderTime(80)
		RecordRenderTime(80)
		if got := StreamRenderIntervalMs(); got != StreamRenderMinIntervalMs {
			t.Fatalf("interval = %v, want %d", got, StreamRenderMinIntervalMs)
		}
	})

	t.Run("spaces frames by twice the median recent render cost", func(t *testing.T) {
		ResetRenderPacing()
		SetStreamingRenderActive(true)
		for _, cost := range []float64{40, 40, 40} {
			RecordRenderTime(cost)
		}
		if got := StreamRenderIntervalMs(); got != 80 {
			t.Fatalf("interval = %v, want 80", got)
		}
	})

	t.Run("ignores a single slow frame and caps the interval", func(t *testing.T) {
		ResetRenderPacing()
		SetStreamingRenderActive(true)
		for _, cost := range []float64{20, 20, 20, 160, 20} {
			RecordRenderTime(cost)
		}
		if got := StreamRenderIntervalMs(); got != StreamRenderMinIntervalMs {
			t.Fatalf("interval = %v, want %d", got, StreamRenderMinIntervalMs)
		}
		for _, cost := range []float64{200, 200, 200} {
			RecordRenderTime(cost)
		}
		if got := StreamRenderIntervalMs(); got != StreamRenderMaxIntervalMs {
			t.Fatalf("interval = %v, want %d", got, StreamRenderMaxIntervalMs)
		}
	})

	t.Run("records only while streaming is active and clears on stop", func(t *testing.T) {
		ResetRenderPacing()
		RecordRenderTime(500)
		if got := StreamRenderIntervalMs(); got != StreamRenderMinIntervalMs {
			t.Fatalf("interval = %v, want %d", got, StreamRenderMinIntervalMs)
		}
		SetStreamingRenderActive(true)
		for _, cost := range []float64{50, 50, 50} {
			RecordRenderTime(cost)
		}
		if got := StreamRenderIntervalMs(); got != 100 {
			t.Fatalf("interval = %v, want 100", got)
		}
		SetStreamingRenderActive(false)
		if got := StreamRenderIntervalMs(); got != StreamRenderMinIntervalMs {
			t.Fatalf("interval = %v, want %d", got, StreamRenderMinIntervalMs)
		}
	})
}
