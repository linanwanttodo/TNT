// 电源策略测试：默认值、未知状态、低/临界电量降级、外接电源与自定义阈值。
// 来源：core/util/powerPolicy.vitest.ts
package util

import (
	"math"
	"strings"
	"testing"
)

func powerFloat(value float64) *float64 { return &value }
func powerBool(value bool) *bool        { return &value }
func powerInt(value int) *int           { return &value }

func batteryState(percent float64) *PowerState {
	return &PowerState{
		Percent:  powerFloat(percent),
		Charging: powerBool(false),
		Plugged:  powerBool(false),
		Source:   "battery",
	}
}

func TestResolvePowerPolicy(t *testing.T) {
	t.Run("exports the documented defaults", func(t *testing.T) {
		if DefaultLowBatteryThreshold != 30 || DefaultCriticalBatteryThreshold != 15 ||
			DefaultLowBatteryConcurrency != 2 || DefaultCriticalBatteryConcurrency != 2 {
			t.Errorf("defaults changed")
		}
	})

	t.Run("leaves missing, desktop and unknown states non-degraded", func(t *testing.T) {
		states := []*PowerState{
			nil,
			{Source: "unknown"},
			{Percent: powerFloat(10), Source: "unknown"},
			{Percent: powerFloat(100), Source: "unknown"},
			{Percent: nil, Charging: powerBool(false), Plugged: powerBool(false), Source: "battery"},
		}
		for _, state := range states {
			policy := ResolvePowerPolicy(state)
			if policy.Level != PowerPolicyUnknown ||
				policy.EffectiveConcurrency(8) != 8 ||
				policy.EffectiveConcurrency(1) != 1 ||
				policy.PauseHeavyTasks ||
				policy.PauseAutonomousGoals ||
				policy.Warning != nil {
				t.Errorf("policy for %#v = %#v", state, policy)
			}
		}
	})

	t.Run("caps low battery concurrency to 2 and pauses heavy tasks", func(t *testing.T) {
		for _, percent := range []float64{30, 24, 16} {
			policy := ResolvePowerPolicy(batteryState(percent))
			if policy.Level != PowerPolicyLow {
				t.Errorf("level = %q, want low", policy.Level)
			}
			if policy.EffectiveConcurrency(8) != 2 || policy.EffectiveConcurrency(2) != 2 || policy.EffectiveConcurrency(1) != 1 {
				t.Errorf("concurrency cap wrong: %d %d %d", policy.EffectiveConcurrency(8), policy.EffectiveConcurrency(2), policy.EffectiveConcurrency(1))
			}
			if !policy.PauseHeavyTasks || policy.PauseAutonomousGoals {
				t.Errorf("pause flags = %v %v", policy.PauseHeavyTasks, policy.PauseAutonomousGoals)
			}
			if policy.Warning == nil || !strings.Contains(strings.ToLower(*policy.Warning), "plug in") || !strings.Contains(*policy.Warning, "24%") && percent == 24 {
				t.Errorf("warning = %v", policy.Warning)
			}
			if policy.Warning != nil && !strings.Contains(*policy.Warning, "30%") && percent == 30 {
				t.Errorf("warning missing percent: %v", *policy.Warning)
			}
		}
	})

	t.Run("also pauses autonomous goals at critical battery", func(t *testing.T) {
		for _, percent := range []float64{15, 10, 0} {
			policy := ResolvePowerPolicy(batteryState(percent))
			if policy.Level != PowerPolicyCritical || policy.EffectiveConcurrency(8) != 2 ||
				!policy.PauseHeavyTasks || !policy.PauseAutonomousGoals {
				t.Errorf("critical policy wrong for %v: %#v", percent, policy)
			}
			if policy.Warning == nil || !strings.Contains(strings.ToLower(*policy.Warning), "plug in") ||
				!strings.Contains(strings.ToLower(*policy.Warning), "critical") {
				t.Errorf("warning = %v", policy.Warning)
			}
		}
	})

	t.Run("keeps charge above the low threshold normal even on battery", func(t *testing.T) {
		policy := ResolvePowerPolicy(batteryState(31))
		if policy.Level != PowerPolicyNormal || policy.EffectiveConcurrency(8) != 8 ||
			policy.PauseHeavyTasks || policy.PauseAutonomousGoals || policy.Warning != nil {
			t.Errorf("policy = %#v", policy)
		}
	})

	t.Run("treats any single battery signal as battery operation", func(t *testing.T) {
		states := []*PowerState{
			{Percent: powerFloat(20), Charging: powerBool(false), Source: "unknown"},
			{Percent: powerFloat(20), Plugged: powerBool(false), Source: "unknown"},
			{Percent: powerFloat(20), Source: "battery"},
		}
		for _, state := range states {
			if policy := ResolvePowerPolicy(state); policy.Level != PowerPolicyLow {
				t.Errorf("level for %#v = %q, want low", state, policy.Level)
			}
		}
	})

	t.Run("returns normal when charging or plugged in, even at a low percentage", func(t *testing.T) {
		states := []*PowerState{
			{Percent: powerFloat(5), Charging: powerBool(true), Plugged: powerBool(true), Source: "ac"},
			{Percent: powerFloat(5), Charging: powerBool(true), Plugged: powerBool(false), Source: "unknown"},
			{Percent: powerFloat(5), Plugged: powerBool(true), Source: "unknown"},
			{Percent: powerFloat(5), Source: "ac"},
		}
		for _, state := range states {
			policy := ResolvePowerPolicy(state)
			if policy.Level != PowerPolicyNormal || policy.EffectiveConcurrency(8) != 8 ||
				policy.PauseHeavyTasks || policy.PauseAutonomousGoals || policy.Warning != nil {
				t.Errorf("policy = %#v", policy)
			}
		}
	})

	t.Run("honors custom thresholds and concurrency caps", func(t *testing.T) {
		options := PowerPolicyOptions{
			LowThreshold:        powerFloat(50),
			CriticalThreshold:   powerFloat(20),
			LowConcurrency:      powerInt(3),
			CriticalConcurrency: powerInt(1),
		}
		if level := ResolvePowerPolicy(batteryState(51), options).Level; level != PowerPolicyNormal {
			t.Errorf("51 level = %q", level)
		}
		low := ResolvePowerPolicy(batteryState(50), options)
		if low.Level != PowerPolicyLow || !low.PauseHeavyTasks || low.PauseAutonomousGoals || low.EffectiveConcurrency(8) != 3 {
			t.Errorf("low policy = %#v", low)
		}
		critical := ResolvePowerPolicy(batteryState(20), options)
		if critical.Level != PowerPolicyCritical || critical.EffectiveConcurrency(8) != 1 {
			t.Errorf("critical policy = %#v", critical)
		}
	})

	t.Run("treats a battery reading without a valid percentage as unknown", func(t *testing.T) {
		for _, percent := range []float64{-1, 101, math.NaN()} {
			policy := ResolvePowerPolicy(batteryState(percent))
			if policy.Level != PowerPolicyUnknown || policy.EffectiveConcurrency(8) != 8 || policy.Warning != nil {
				t.Errorf("policy for %v = %#v", percent, policy)
			}
		}
	})
}
