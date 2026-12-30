// 电源策略：把电池状态解析成纯策略，决定并发上限与是否暂停重任务/自主目标。
//
// 来源：core/util/powerPolicy.ts
package util

import (
	"fmt"
	"math"
)

// 默认电量阈值（达到或低于该百分比时降级）与并发上限。
const (
	DefaultLowBatteryThreshold        = 30.0
	DefaultCriticalBatteryThreshold   = 15.0
	DefaultLowBatteryConcurrency      = 2
	DefaultCriticalBatteryConcurrency = 2
)

// PowerPolicyDefaults 是默认阈值与并发上限的组合。
var PowerPolicyDefaults = struct {
	LowThreshold        float64
	CriticalThreshold   float64
	LowConcurrency      int
	CriticalConcurrency int
}{
	LowThreshold:        DefaultLowBatteryThreshold,
	CriticalThreshold:   DefaultCriticalBatteryThreshold,
	LowConcurrency:      DefaultLowBatteryConcurrency,
	CriticalConcurrency: DefaultCriticalBatteryConcurrency,
}

// PowerPolicyLevel 是策略级别。
type PowerPolicyLevel string

const (
	PowerPolicyNormal   PowerPolicyLevel = "normal"
	PowerPolicyLow      PowerPolicyLevel = "low"
	PowerPolicyCritical PowerPolicyLevel = "critical"
	PowerPolicyUnknown  PowerPolicyLevel = "unknown"
)

// PowerPolicyOptions 是可选的自定义阈值与并发上限。
type PowerPolicyOptions struct {
	LowThreshold        *float64
	CriticalThreshold   *float64
	LowConcurrency      *int
	CriticalConcurrency *int
}

// PowerPolicy 是解析后的纯策略。
type PowerPolicy struct {
	Level                PowerPolicyLevel
	EffectiveConcurrency func(baseLimit int) int
	PauseHeavyTasks      bool
	PauseAutonomousGoals bool
	Warning              *string
}

func normalizeThreshold(value *float64, fallback float64) float64 {
	if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) {
		return fallback
	}
	return math.Min(100, math.Max(0, *value))
}

func normalizeConcurrencyPtr(value *int, fallback int) int {
	if value == nil {
		return fallback
	}
	if *value < 1 {
		return 1
	}
	return *value
}

func normalizeBaseLimit(baseLimit int) int {
	if baseLimit < 1 {
		return 1
	}
	return baseLimit
}

func nonDegradedPolicy(level PowerPolicyLevel) PowerPolicy {
	return PowerPolicy{
		Level: level,
		EffectiveConcurrency: func(baseLimit int) int {
			return normalizeBaseLimit(baseLimit)
		},
		PauseHeavyTasks:      false,
		PauseAutonomousGoals: false,
	}
}

func degradedPolicy(level PowerPolicyLevel, percent float64, concurrency int) PowerPolicy {
	warning := ""
	if level == PowerPolicyCritical {
		warning = fmt.Sprintf("Battery critical (%v%%): autonomous goals are paused and concurrency is limited. Plug in now.", percent)
	} else {
		warning = fmt.Sprintf("Battery low (%v%%): concurrency is limited and heavy tasks are paused. Plug in to restore normal limits.", percent)
	}
	return PowerPolicy{
		Level: level,
		EffectiveConcurrency: func(baseLimit int) int {
			return minInt(normalizeBaseLimit(baseLimit), concurrency)
		},
		PauseHeavyTasks:      true,
		PauseAutonomousGoals: level == PowerPolicyCritical,
		Warning:              &warning,
	}
}

// ResolvePowerPolicy 把电源状态解析成策略；只有明确处于电池供电且有有效百分比时才降级。
func ResolvePowerPolicy(state *PowerState, options ...PowerPolicyOptions) PowerPolicy {
	if state == nil {
		return nonDegradedPolicy(PowerPolicyUnknown)
	}

	onExternalPower := (state.Charging != nil && *state.Charging) ||
		(state.Plugged != nil && *state.Plugged) ||
		state.Source == "ac"
	if onExternalPower {
		return nonDegradedPolicy(PowerPolicyNormal)
	}

	onBattery := (state.Charging != nil && !*state.Charging) ||
		(state.Plugged != nil && !*state.Plugged) ||
		state.Source == "battery"
	if !onBattery {
		return nonDegradedPolicy(PowerPolicyUnknown)
	}

	if state.Percent == nil || math.IsNaN(*state.Percent) || math.IsInf(*state.Percent, 0) ||
		*state.Percent < 0 || *state.Percent > 100 {
		return nonDegradedPolicy(PowerPolicyUnknown)
	}
	percent := *state.Percent

	var opts PowerPolicyOptions
	if len(options) > 0 {
		opts = options[0]
	}
	lowThreshold := normalizeThreshold(opts.LowThreshold, DefaultLowBatteryThreshold)
	criticalThreshold := math.Min(lowThreshold, normalizeThreshold(opts.CriticalThreshold, DefaultCriticalBatteryThreshold))
	lowConcurrency := normalizeConcurrencyPtr(opts.LowConcurrency, DefaultLowBatteryConcurrency)
	criticalConcurrency := normalizeConcurrencyPtr(opts.CriticalConcurrency, DefaultCriticalBatteryConcurrency)

	if percent <= criticalThreshold {
		return degradedPolicy(PowerPolicyCritical, percent, criticalConcurrency)
	}
	if percent <= lowThreshold {
		return degradedPolicy(PowerPolicyLow, percent, lowConcurrency)
	}
	return nonDegradedPolicy(PowerPolicyNormal)
}
