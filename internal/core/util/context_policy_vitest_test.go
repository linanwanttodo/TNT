// 上下文阈值策略测试。
// 来源：core/util/contextPolicy.vitest.ts
package util

import (
	"math"
	"strings"
	"testing"
)

func TestCalculateContextBudget(t *testing.T) {
	t.Run("compacts at 90% of the window, the Cursor trigger", func(t *testing.T) {
		budget, err := CalculateContextBudget(128_000, 8_000, DefaultContextPolicy)
		if err != nil {
			t.Fatal(err)
		}
		if budget != (ContextBudget{CompactAtTokens: 115_200, RetainTokens: 19_200}) {
			t.Errorf("budget = %+v", budget)
		}
		budget, err = CalculateContextBudget(1_000_000, 64_000, DefaultContextPolicy)
		if err != nil {
			t.Fatal(err)
		}
		if budget != (ContextBudget{CompactAtTokens: 900_000, RetainTokens: 32_000}) {
			t.Errorf("budget = %+v", budget)
		}
	})

	t.Run("never plans an input that leaves the reply no room", func(t *testing.T) {
		budget, err := CalculateContextBudget(128_000, 80_000, DefaultContextPolicy)
		if err != nil {
			t.Fatal(err)
		}
		if budget != (ContextBudget{CompactAtTokens: 47_936, RetainTokens: 7_680}) {
			t.Errorf("budget = %+v", budget)
		}
	})

	t.Run("still honors an operator-imposed ceiling", func(t *testing.T) {
		policy := DefaultContextPolicy
		ceiling := 60_000.0
		policy.CompactCeilingTokens = &ceiling
		budget, err := CalculateContextBudget(128_000, 8_000, policy)
		if err != nil {
			t.Fatal(err)
		}
		if budget != (ContextBudget{CompactAtTokens: 60_000, RetainTokens: 19_200}) {
			t.Errorf("budget = %+v", budget)
		}
	})

	t.Run("rejects budgets with no safe input space", func(t *testing.T) {
		if _, err := CalculateContextBudget(64, 0, DefaultContextPolicy); err == nil ||
			!strings.Contains(err.Error(), "Context window has no safe input space") {
			t.Errorf("error = %v, want no safe input space", err)
		}
		policy := DefaultContextPolicy
		zero := 0.0
		policy.CompactCeilingTokens = &zero
		if _, err := CalculateContextBudget(128_000, 8_000, policy); err == nil ||
			!strings.Contains(err.Error(), "Invalid context budget configuration") {
			t.Errorf("error = %v, want invalid configuration", err)
		}
	})
}

func TestCalculateMaxOutputTokens(t *testing.T) {
	t.Run("shrinks output tokens to the remaining context budget", func(t *testing.T) {
		got, err := CalculateMaxOutputTokens(16_000, 15_000, 4_000, 64)
		if err != nil || got != 936 {
			t.Errorf("got = %d, %v; want 936", got, err)
		}
	})

	t.Run("does not increase the configured output limit", func(t *testing.T) {
		got, err := CalculateMaxOutputTokens(16_000, 1_000, 4_000, 64)
		if err != nil || got != 4_000 {
			t.Errorf("got = %d, %v; want 4000", got, err)
		}
	})

	t.Run("returns zero when the input has exhausted the safe output space", func(t *testing.T) {
		got, err := CalculateMaxOutputTokens(16_000, 16_000, 4_000, 64)
		if err != nil || got != 0 {
			t.Errorf("got = %d, %v; want 0", got, err)
		}
	})
}

func policyEqual(a, b ContextPolicy) bool {
	if a.CompactRatio != b.CompactRatio || a.RetainRatio != b.RetainRatio || a.OutputHeadroomTokens != b.OutputHeadroomTokens {
		return false
	}
	if (a.CompactCeilingTokens == nil) != (b.CompactCeilingTokens == nil) {
		return false
	}
	if a.CompactCeilingTokens != nil && *a.CompactCeilingTokens != *b.CompactCeilingTokens {
		return false
	}
	if (a.RetainCeilingTokens == nil) != (b.RetainCeilingTokens == nil) {
		return false
	}
	if a.RetainCeilingTokens != nil && *a.RetainCeilingTokens != *b.RetainCeilingTokens {
		return false
	}
	return true
}

func TestResolveContextPolicy(t *testing.T) {
	t.Run("returns the defaults when nothing is configured", func(t *testing.T) {
		got := ResolveContextPolicy(ContextPolicyOverrides{})
		if !policyEqual(got, DefaultContextPolicy) {
			t.Errorf("policy = %+v, want %+v", got, DefaultContextPolicy)
		}
	})

	t.Run("applies user thresholds", func(t *testing.T) {
		got := ResolveContextPolicy(ContextPolicyOverrides{
			CompactRatio:         floatPtrForTest(0.8),
			RetainRatio:          floatPtrForTest(0.25),
			CompactCeilingTokens: floatPtrForTest(150_000),
			KeepRecentTokens:     floatPtrForTest(16_000),
			OutputHeadroomTokens: floatPtrForTest(128),
		})
		want := ContextPolicy{
			CompactRatio:         0.8,
			RetainRatio:          0.25,
			OutputHeadroomTokens: 128,
			CompactCeilingTokens: floatPtrForTest(150_000),
			RetainCeilingTokens:  floatPtrForTest(16_000),
		}
		if !policyEqual(got, want) {
			t.Errorf("policy = %+v, want %+v", got, want)
		}
	})

	t.Run("drops values that cannot produce a budget instead of throwing", func(t *testing.T) {
		policy := ResolveContextPolicy(ContextPolicyOverrides{
			CompactRatio:         floatPtrForTest(1.5),
			RetainRatio:          floatPtrForTest(0),
			CompactCeilingTokens: floatPtrForTest(-10),
			KeepRecentTokens:     floatPtrForTest(math.NaN()),
		})
		if policy.CompactRatio != 0.9 || policy.RetainRatio != 0.16 {
			t.Errorf("ratios = %v/%v, want 0.9/0.16", policy.CompactRatio, policy.RetainRatio)
		}
		if policy.CompactCeilingTokens != nil {
			t.Errorf("compactCeiling = %v, want nil", *policy.CompactCeilingTokens)
		}
		if policy.RetainCeilingTokens == nil || *policy.RetainCeilingTokens != 32_000 {
			t.Errorf("retainCeiling = %v, want 32000", policy.RetainCeilingTokens)
		}
		if _, err := CalculateContextBudget(200_000, 32_000, policy); err != nil {
			t.Errorf("resolved policy should be usable: %v", err)
		}
	})
}
