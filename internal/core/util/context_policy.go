// 上下文阈值策略：按模型窗口计算压缩阈值、保留尾部与最大输出 token。
//
// 来源：core/util/contextPolicy.ts
package util

import (
	"errors"
	"math"
)

// ContextPolicy 是一组上下文阈值配置。
type ContextPolicy struct {
	CompactRatio         float64
	RetainRatio          float64
	OutputHeadroomTokens float64
	// CompactCeilingTokens 可选的绝对压缩阈值上限；省略时只按比例决定。
	// 过去默认固定上限是错的：1M 模型在 10% 处被压缩，固定前缀已超上限的会话
	// 每轮都压缩而死循环。需要旧行为的部署可设置上限。
	CompactCeilingTokens *float64
	// RetainCeilingTokens 绝对保留尾部上限；窗口再大也只保留最近一两轮。
	RetainCeilingTokens *float64
}

func floatPtr(v float64) *float64 { return &v }

// DefaultContextPolicy 是默认策略（对应 TS 的 CONTEXT_POLICY_REGISTRY.default）。
var DefaultContextPolicy = ContextPolicy{
	CompactRatio:         0.9,
	RetainRatio:          0.16,
	OutputHeadroomTokens: 64,
	RetainCeilingTokens:  floatPtr(32_000),
}

// ContextPolicyRegistry 是可按名字取得的策略表。
var ContextPolicyRegistry = map[string]ContextPolicy{
	"default": DefaultContextPolicy,
}

// ContextBudget 是计算出的阈值。
type ContextBudget struct {
	CompactAtTokens int
	RetainTokens    int
}

// CalculateContextBudget 按窗口、预留输出与策略计算压缩阈值。
func CalculateContextBudget(contextWindow, reservedOutputTokens float64, policy ContextPolicy) (ContextBudget, error) {
	ceiling := policy.CompactCeilingTokens
	retainCeiling := policy.RetainCeilingTokens
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	if !finite(contextWindow) || !finite(reservedOutputTokens) ||
		contextWindow <= 0 || reservedOutputTokens < 0 ||
		policy.CompactRatio <= 0 || policy.CompactRatio >= 1 ||
		policy.RetainRatio <= 0 || policy.RetainRatio >= 1 ||
		policy.OutputHeadroomTokens < 0 ||
		(ceiling != nil && (!finite(*ceiling) || *ceiling <= 0)) ||
		(retainCeiling != nil && (!finite(*retainCeiling) || *retainCeiling <= 0)) {
		return ContextBudget{}, errors.New("Invalid context budget configuration")
	}

	inputCapacity := contextWindow - reservedOutputTokens
	ratioBound := math.Floor(contextWindow * policy.CompactRatio)
	upper := ratioBound
	if ceiling != nil {
		upper = math.Min(ratioBound, *ceiling)
	}
	compactAtTokens := math.Min(upper, inputCapacity-policy.OutputHeadroomTokens)
	retainRatioBound := math.Floor(inputCapacity * policy.RetainRatio)
	retainTokens := retainRatioBound
	if retainCeiling != nil {
		retainTokens = math.Min(retainRatioBound, *retainCeiling)
	}

	if compactAtTokens <= 0 || retainTokens >= compactAtTokens {
		return ContextBudget{}, errors.New("Context window has no safe input space")
	}
	return ContextBudget{
		CompactAtTokens: int(compactAtTokens),
		RetainTokens:    int(retainTokens),
	}, nil
}

// CalculateMaxOutputTokens 在剩余上下文里收缩输出上限（不会超过配置值）。
func CalculateMaxOutputTokens(contextWindow, inputTokens, configuredMaxTokens, outputHeadroomTokens float64) (int, error) {
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	if !finite(contextWindow) || !finite(inputTokens) || !finite(configuredMaxTokens) ||
		contextWindow < 0 || inputTokens < 0 || configuredMaxTokens < 0 || outputHeadroomTokens < 0 {
		return 0, errors.New("Invalid output token budget configuration")
	}
	remaining := math.Floor(contextWindow - inputTokens - outputHeadroomTokens)
	value := math.Min(configuredMaxTokens, remaining)
	if value < 0 {
		value = 0
	}
	return int(value), nil
}

// ContextPolicyOverrides 是用户可调的阈值覆盖；每个字段都可省略。
type ContextPolicyOverrides struct {
	CompactRatio         *float64
	RetainRatio          *float64
	OutputHeadroomTokens *float64
	CompactCeilingTokens *float64
	RetainCeilingTokens  *float64
	// KeepRecentTokens 是 RetainCeilingTokens 的别名。
	KeepRecentTokens *float64
}

func validRatio(value *float64) (float64, bool) {
	if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) || *value <= 0 || *value >= 1 {
		return 0, false
	}
	return *value, true
}

func validTokens(value *float64, allowZero bool) (float64, bool) {
	if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) {
		return 0, false
	}
	if allowZero {
		if *value < 0 {
			return 0, false
		}
	} else if *value <= 0 {
		return 0, false
	}
	return math.Floor(*value), true
}

// ResolveContextPolicy 把用户覆盖项合并到默认策略上，
// 丢弃无法产生预算的值（比例越界、非正上限），让设置里的笔误退回默认而不是在压缩时抛错。
func ResolveContextPolicy(overrides ContextPolicyOverrides) ContextPolicy {
	compactCeiling, hasCompactCeiling := validTokens(overrides.CompactCeilingTokens, false)
	retainCeiling, hasRetainCeiling := validTokens(overrides.RetainCeilingTokens, false)
	if !hasRetainCeiling {
		retainCeiling, hasRetainCeiling = validTokens(overrides.KeepRecentTokens, false)
	}
	if !hasRetainCeiling && DefaultContextPolicy.RetainCeilingTokens != nil {
		retainCeiling = *DefaultContextPolicy.RetainCeilingTokens
		hasRetainCeiling = true
	}

	policy := ContextPolicy{
		CompactRatio:         DefaultContextPolicy.CompactRatio,
		RetainRatio:          DefaultContextPolicy.RetainRatio,
		OutputHeadroomTokens: DefaultContextPolicy.OutputHeadroomTokens,
	}
	if ratio, ok := validRatio(overrides.CompactRatio); ok {
		policy.CompactRatio = ratio
	}
	if ratio, ok := validRatio(overrides.RetainRatio); ok {
		policy.RetainRatio = ratio
	}
	if headroom, ok := validTokens(overrides.OutputHeadroomTokens, true); ok {
		policy.OutputHeadroomTokens = headroom
	}
	if hasCompactCeiling {
		policy.CompactCeilingTokens = floatPtr(compactCeiling)
	}
	if hasRetainCeiling {
		policy.RetainCeilingTokens = floatPtr(retainCeiling)
	}
	return policy
}
