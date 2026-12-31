// 自动压缩预算与熔断状态测试。
// 来源：core/util/autoCompaction.vitest.ts
package util

import (
	"math"
	"testing"
)

func floatPtrForTest(v float64) *float64 { return &v }

func TestResolveDynamicCompactionBudget(t *testing.T) {
	t.Run("reserves the summary output and tier buffer on a 200k window", func(t *testing.T) {
		budget, err := ResolveDynamicCompactionBudget(200_000, DynamicCompactionOverrides{})
		if err != nil {
			t.Fatal(err)
		}
		want := DynamicCompactionBudget{
			ReserveTokens:         33_000,
			CompactAtTokens:       167_000,
			KeepRecentTokens:      20_000,
			RetainTokens:          20_000,
			EffectiveWindowTokens: 180_000,
			ReserveSummaryTokens:  20_000,
			BufferTokens:          13_000,
			PredictGrowthTokens:   35_000,
			PredictAtTokens:       132_000,
		}
		if budget != want {
			t.Errorf("budget = %+v, want %+v", budget, want)
		}
	})

	t.Run("scales the buffer tier up on a 1M window", func(t *testing.T) {
		budget, err := ResolveDynamicCompactionBudget(1_000_000, DynamicCompactionOverrides{})
		if err != nil {
			t.Fatal(err)
		}
		if budget.ReserveTokens != 70_000 || budget.CompactAtTokens != 930_000 || budget.KeepRecentTokens != 30_000 || budget.RetainTokens != 30_000 ||
			budget.BufferTokens != 50_000 || budget.EffectiveWindowTokens != 980_000 {
			t.Errorf("budget = %+v", budget)
		}
	})

	t.Run("keeps half of a 32k window in reserve instead of overflowing it", func(t *testing.T) {
		budget, err := ResolveDynamicCompactionBudget(32_000, DynamicCompactionOverrides{})
		if err != nil {
			t.Fatal(err)
		}
		if budget.ReserveTokens != 24_000 || budget.CompactAtTokens != 8_000 || budget.RetainTokens != 4_000 {
			t.Errorf("budget = %+v", budget)
		}
		if budget.RetainTokens >= budget.CompactAtTokens {
			t.Errorf("retain %d should be below compactAt %d", budget.RetainTokens, budget.CompactAtTokens)
		}
	})

	t.Run("scales down for a tiny window rather than triggering at zero", func(t *testing.T) {
		budget, err := ResolveDynamicCompactionBudget(8_192, DynamicCompactionOverrides{})
		if err != nil {
			t.Fatal(err)
		}
		if budget.CompactAtTokens <= 0 || budget.RetainTokens <= 0 {
			t.Errorf("budget = %+v", budget)
		}
		if budget.RetainTokens >= budget.CompactAtTokens {
			t.Errorf("retain %d should be below compactAt %d", budget.RetainTokens, budget.CompactAtTokens)
		}
	})

	t.Run("honours ceiling and retain overrides only as caps", func(t *testing.T) {
		budget, err := ResolveDynamicCompactionBudget(200_000, DynamicCompactionOverrides{
			CeilingTokens:       floatPtrForTest(100_000),
			RetainCeilingTokens: floatPtrForTest(5_000),
		})
		if err != nil {
			t.Fatal(err)
		}
		if budget.CompactAtTokens != 100_000 || budget.RetainTokens != 5_000 {
			t.Errorf("budget = %+v", budget)
		}
	})
}

func TestShouldAutoCompactTokens(t *testing.T) {
	t.Run("fires only past the effective window minus buffer", func(t *testing.T) {
		state := NewAutoCompactionState()
		if ShouldAutoCompactTokens(floatPtrForTest(167_000), 200_000, state, AutoCompactionOptions{}) {
			t.Error("167k on 200k should not fire")
		}
		if !ShouldAutoCompactTokens(floatPtrForTest(167_001), 200_000, state, AutoCompactionOptions{}) {
			t.Error("167001 on 200k should fire")
		}
		if ShouldAutoCompactTokens(floatPtrForTest(180_001), 1_000_000, state, AutoCompactionOptions{}) {
			t.Error("180001 on 1M should not fire")
		}
	})

	t.Run("does nothing without a usable measurement", func(t *testing.T) {
		state := NewAutoCompactionState()
		if ShouldAutoCompactTokens(nil, 200_000, state, AutoCompactionOptions{}) {
			t.Error("nil tokens should not fire")
		}
		nan := math.NaN()
		if ShouldAutoCompactTokens(&nan, 200_000, state, AutoCompactionOptions{}) {
			t.Error("NaN tokens should not fire")
		}
	})

	t.Run("does not start a second compaction while one is running", func(t *testing.T) {
		state := NewAutoCompactionState()
		state.InFlight = true
		if ShouldAutoCompactTokens(floatPtrForTest(199_000), 200_000, state, AutoCompactionOptions{}) {
			t.Error("in-flight compaction should block")
		}
		if ShouldAutoCompactTokens(floatPtrForTest(199_000), 200_000, state, AutoCompactionOptions{Force: true}) {
			t.Error("force should not bypass in-flight guard")
		}
	})

	t.Run("force bypasses the trigger, and the breaker exactly once", func(t *testing.T) {
		state := NewAutoCompactionState()
		if !ShouldAutoCompactTokens(floatPtrForTest(10), 200_000, state, AutoCompactionOptions{Force: true}) {
			t.Fatal("force should bypass trigger")
		}
		for i := 0; i < MaxConsecutiveCompactionFailures; i++ {
			state = RecordCompactionFailure(state)
		}
		if !IsCompactionBreakerTripped(state) {
			t.Fatal("breaker should be tripped")
		}
		if ShouldAutoCompactTokens(floatPtrForTest(199_000), 200_000, state, AutoCompactionOptions{}) {
			t.Error("tripped breaker should block")
		}
		if !CanForceCompactPastBreaker(state) {
			t.Error("first force should be allowed")
		}
		if !ShouldAutoCompactTokens(floatPtrForTest(199_000), 200_000, state, AutoCompactionOptions{Force: true}) {
			t.Error("first force past breaker should run")
		}

		state = RecordForceBypassUsed(state)
		if CanForceCompactPastBreaker(state) {
			t.Error("bypass should be spent")
		}
		if ShouldAutoCompactTokens(floatPtrForTest(199_000), 200_000, state, AutoCompactionOptions{Force: true}) {
			t.Error("second force should be refused")
		}

		state = RecordCompactionSuccess(state)
		if IsCompactionBreakerTripped(state) {
			t.Error("success should clear breaker")
		}
		for i := 0; i < MaxConsecutiveCompactionFailures; i++ {
			state = RecordCompactionFailure(state)
		}
		if !CanForceCompactPastBreaker(state) {
			t.Error("bypass should be re-armed after success")
		}
	})
}

func TestAutoCompactionFailureTracking(t *testing.T) {
	t.Run("counts consecutive failures and resets on success", func(t *testing.T) {
		state := NewAutoCompactionState()
		state = RecordCompactionFailure(state)
		state = RecordCompactionFailure(state)
		if state.ConsecutiveFailures != 2 {
			t.Errorf("consecutiveFailures = %d, want 2", state.ConsecutiveFailures)
		}
		state = RecordCompactionSuccess(state)
		if state.ConsecutiveFailures != 0 || state.ConsecutiveNoProgress != 0 {
			t.Errorf("counters not reset: %+v", state)
		}
	})

	t.Run("trips the breaker on repeated no-progress compactions", func(t *testing.T) {
		state := NewAutoCompactionState()
		state = RecordCompactionNoProgress(state)
		state = RecordCompactionNoProgress(state)
		if IsCompactionBreakerTripped(state) {
			t.Error("two no-progress rounds should not trip breaker")
		}
		state = RecordCompactionNoProgress(state)
		if !IsCompactionBreakerTripped(state) {
			t.Error("three no-progress rounds should trip breaker")
		}
		if state.ConsecutiveFailures != 0 {
			t.Errorf("consecutiveFailures = %d, want 0", state.ConsecutiveFailures)
		}
	})
}
