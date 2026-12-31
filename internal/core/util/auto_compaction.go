// 自动压缩预算与熔断状态机：决定何时压缩对话、何时停止重试。
//
// 触发点按模型真实窗口动态计算：有效窗口 = 窗口 − min(最大输出, 20k)，
// 阈值 = 有效窗口 − buffer（按窗口档位 13k/30k/50k）；
// 另设预测增长预留（min(最大输出, 20k) + 15k），在请求前提前触发压缩。
// 保留尾部为窗口的十分之一并钳在 [8k, 30k]，因此压缩后留下的是最近一两轮。
//
// 来源：core/util/autoCompaction.ts
package util

import (
	"errors"
	"math"
)

const (
	// CompactionReserveSummaryCap 是摘要输出预留的上限。
	CompactionReserveSummaryCap = 20_000
	// CompactionBufferSmallTokens / Medium / Large 是按窗口档位取的压缩 buffer。
	CompactionBufferSmallTokens  = 13_000
	CompactionBufferMediumTokens = 30_000
	CompactionBufferLargeTokens  = 50_000
	// CompactionBufferMediumWindow / LargeWindow 是 buffer 换档的窗口阈值。
	CompactionBufferMediumWindow = 400_000
	CompactionBufferLargeWindow  = 800_000
	// CompactionPredictGrowthBase 是预测下一轮增长时额外预留的 token。
	CompactionPredictGrowthBase = 15_000
	// CompactionKeepRecentRatio 是压缩后原样保留的窗口比例。
	CompactionKeepRecentRatio     = 0.1
	CompactionKeepRecentMinTokens = 8_000
	CompactionKeepRecentMaxTokens = 30_000
)

// DynamicCompactionBudget 是某个上下文窗口的压缩预算。
type DynamicCompactionBudget struct {
	ReserveTokens         int
	CompactAtTokens       int
	KeepRecentTokens      int
	RetainTokens          int
	EffectiveWindowTokens int
	ReserveSummaryTokens  int
	BufferTokens          int
	// PredictGrowthTokens 是下一轮可能新增的 token 预留。
	PredictGrowthTokens int
	// PredictAtTokens 是加上下一轮增长预测后提前触发压缩的阈值。
	PredictAtTokens int
}

// DynamicCompactionOverrides 是绝对值为单位的覆盖项。
type DynamicCompactionOverrides struct {
	ReserveTokens       *float64
	KeepRecentTokens    *float64
	CeilingTokens       *float64
	RetainCeilingTokens *float64
	// MaxOutputTokens 是模型单次输出上限，用于计算摘要预留与预测增长。
	MaxOutputTokens *float64
}

func clampFloat(value, min, max float64) float64 {
	return math.Min(max, math.Max(min, value))
}

func positiveOverride(value *float64) (float64, bool) {
	if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) || *value <= 0 {
		return 0, false
	}
	return math.Floor(*value), true
}

// bufferTokensForWindow 返回窗口档位对应的压缩 buffer。
func bufferTokensForWindow(window float64) float64 {
	if window >= CompactionBufferLargeWindow {
		return CompactionBufferLargeTokens
	}
	if window >= CompactionBufferMediumWindow {
		return CompactionBufferMediumTokens
	}
	return CompactionBufferSmallTokens
}

// ResolveDynamicCompactionBudget 计算一个窗口的压缩预算。
// 极小窗口会把摘要预留与 buffer 缩到有效窗口的一半，而不是产生 <=0 的触发点。
func ResolveDynamicCompactionBudget(contextWindow float64, overrides DynamicCompactionOverrides) (DynamicCompactionBudget, error) {
	if math.IsNaN(contextWindow) || math.IsInf(contextWindow, 0) || contextWindow <= 0 {
		return DynamicCompactionBudget{}, errors.New("Invalid context window for compaction budget")
	}
	window := math.Floor(contextWindow)

	maxOutput := float64(CompactionReserveSummaryCap)
	if override, ok := positiveOverride(overrides.MaxOutputTokens); ok {
		maxOutput = override
	}
	reserveSummary := math.Min(maxOutput, CompactionReserveSummaryCap)
	reserveSummary = math.Min(reserveSummary, math.Floor(window/2))
	effectiveWindow := window - reserveSummary

	bufferTokens := bufferTokensForWindow(window)
	if effectiveWindow > 0 {
		bufferTokens = math.Min(bufferTokens, math.Floor(effectiveWindow/2))
	}
	bufferTokens = math.Max(0, bufferTokens)

	compactAtTokens := effectiveWindow - bufferTokens
	reserveTokens := window - compactAtTokens
	if override, ok := positiveOverride(overrides.ReserveTokens); ok {
		reserveTokens = math.Min(override, math.Floor(window/2))
		compactAtTokens = window - reserveTokens
	}
	if ceiling, ok := positiveOverride(overrides.CeilingTokens); ok {
		compactAtTokens = math.Min(compactAtTokens, ceiling)
	}
	compactAtTokens = math.Max(1, compactAtTokens)

	keepRecentTokens := 0.0
	if override, ok := positiveOverride(overrides.KeepRecentTokens); ok {
		keepRecentTokens = override
	} else {
		keepRecentTokens = clampFloat(
			math.Round(window*CompactionKeepRecentRatio),
			CompactionKeepRecentMinTokens,
			CompactionKeepRecentMaxTokens,
		)
	}
	retainCeiling := math.Inf(1)
	if ceiling, ok := positiveOverride(overrides.RetainCeilingTokens); ok {
		retainCeiling = ceiling
	}
	retainTokens := math.Max(1, math.Min(keepRecentTokens, math.Min(retainCeiling, math.Floor(compactAtTokens/2))))

	predictGrowth := reserveSummary + CompactionPredictGrowthBase
	if effectiveWindow > 0 {
		predictGrowth = math.Min(predictGrowth, math.Floor(effectiveWindow/4))
	}
	predictAt := math.Max(1, compactAtTokens-predictGrowth)

	return DynamicCompactionBudget{
		ReserveTokens:         int(reserveTokens),
		CompactAtTokens:       int(compactAtTokens),
		KeepRecentTokens:      int(keepRecentTokens),
		RetainTokens:          int(retainTokens),
		EffectiveWindowTokens: int(effectiveWindow),
		ReserveSummaryTokens:  int(reserveSummary),
		BufferTokens:          int(bufferTokens),
		PredictGrowthTokens:   int(predictGrowth),
		PredictAtTokens:       int(predictAt),
	}, nil
}

// MaxConsecutiveCompactionFailures 是连续失败后停止自动压缩的阈值。
const MaxConsecutiveCompactionFailures = 3

// MaxConsecutiveCompactionNoProgress 是连续“压缩后没变短”的停止阈值。
// 摘要没缩短历史不是失败，但反复发生说明触发点不可达，会每轮白付一次模型调用。
const MaxConsecutiveCompactionNoProgress = 3

// AutoCompactionState 是自动压缩的熔断状态。
type AutoCompactionState struct {
	ConsecutiveFailures   int
	ConsecutiveNoProgress int
	InFlight              bool
	ForceBypassUsed       bool
}

// NewAutoCompactionState 返回初始状态。
func NewAutoCompactionState() AutoCompactionState {
	return AutoCompactionState{}
}

// IsCompactionBreakerTripped 报告熔断器是否已触发（自动压缩禁用）。
func IsCompactionBreakerTripped(state AutoCompactionState) bool {
	return state.ConsecutiveFailures >= MaxConsecutiveCompactionFailures ||
		state.ConsecutiveNoProgress >= MaxConsecutiveCompactionNoProgress
}

// CanForceCompactPastBreaker 报告熔断后是否还允许一次强制压缩。
// 仅在第一次强制时成立；成功会清除熔断并重置旁路，失败则旁路已花掉。
func CanForceCompactPastBreaker(state AutoCompactionState) bool {
	return !state.InFlight && IsCompactionBreakerTripped(state) && !state.ForceBypassUsed
}

// RecordForceBypassUsed 用掉熔断后的唯一一次强制机会。
func RecordForceBypassUsed(state AutoCompactionState) AutoCompactionState {
	state.ForceBypassUsed = true
	return state
}

// AutoCompactionOptions 是压缩判断的可选项。
type AutoCompactionOptions struct {
	Force     bool
	Overrides DynamicCompactionOverrides
}

// ShouldAutoCompactTokens 在实测上下文越过动态触发点且熔断器允许时返回 true。
// force 是调用方拿到的外部证据（如提供方以长度拒绝），可绕过触发点，
// 且只绕过熔断器一次。
func ShouldAutoCompactTokens(contextTokens *float64, contextWindow float64, state AutoCompactionState, options AutoCompactionOptions) bool {
	if state.InFlight {
		return false
	}
	if IsCompactionBreakerTripped(state) {
		return options.Force && CanForceCompactPastBreaker(state)
	}
	if options.Force {
		return true
	}
	if contextTokens == nil || math.IsNaN(*contextTokens) || math.IsInf(*contextTokens, 0) ||
		math.IsNaN(contextWindow) || math.IsInf(contextWindow, 0) || contextWindow <= 0 {
		return false
	}
	budget, err := ResolveDynamicCompactionBudget(contextWindow, options.Overrides)
	if err != nil {
		return false
	}
	return *contextTokens > float64(budget.CompactAtTokens)
}

// RecordCompactionSuccess 记录一次成功压缩：清空计数并重置强制旁路。
func RecordCompactionSuccess(state AutoCompactionState) AutoCompactionState {
	state.InFlight = false
	state.ConsecutiveFailures = 0
	state.ConsecutiveNoProgress = 0
	state.ForceBypassUsed = false
	return state
}

// RecordCompactionFailure 记录一次失败压缩。
func RecordCompactionFailure(state AutoCompactionState) AutoCompactionState {
	state.InFlight = false
	state.ConsecutiveFailures++
	return state
}

// RecordCompactionNoProgress 记录一次跑完但没有缩短历史的压缩。
func RecordCompactionNoProgress(state AutoCompactionState) AutoCompactionState {
	state.InFlight = false
	state.ConsecutiveFailures = 0
	state.ConsecutiveNoProgress++
	return state
}
