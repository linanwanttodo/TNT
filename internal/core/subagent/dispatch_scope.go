// 嵌套派发继承的父上下文作用域，以及基于电池状态的并发策略。
//
// 委派运行里的工具调用拿不到该运行的上下文（runAgentTurn 与工具执行器围绕调用方会话构建）。
// 没有作用域时，被召集的 lead 派发的成员会看起来像主会话的顶层派发，深度变 1，
// 嵌套就能绕过深度限制。Go 用 context.Context 代替 TS 的 AsyncLocalStorage，
// 兄弟派发各自持有自己的派生 context，彼此看不到对方的深度或运行。
//
// 来源：core/subagent/dispatchScope.ts
package subagent

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DispatchScope 是嵌套派发继承的父上下文。
type DispatchScope struct {
	Context            *AgentRunContext
	MaxDelegationDepth int
	Runtime            *SubagentRun
}

type dispatchScopeKey struct{}

// RunInDispatchScope 在作用域内执行 task，同时带上 realm 与工作区作用域。
func RunInDispatchScope(ctx context.Context, scope DispatchScope, task func(context.Context)) {
	if ctx == nil {
		ctx = context.Background()
	}
	realmID := RootRealm
	if scope.Context != nil && scope.Context.RealmID != nil {
		realmID = *scope.Context.RealmID
	}
	run := func(inner context.Context) {
		task(context.WithValue(inner, dispatchScopeKey{}, scope))
	}
	RunInRealmScope(ctx, realmID, func(realmCtx context.Context) {
		if scope.Context != nil && scope.Context.WorkspaceRoot != nil {
			util.RunInWorkspaceScope(realmCtx, *scope.Context.WorkspaceRoot, func(inner context.Context) struct{} {
				run(inner)
				return struct{}{}
			})
		} else {
			run(realmCtx)
		}
	})
}

// CurrentDispatchScope 返回 ctx 上的派发作用域。
func CurrentDispatchScope(ctx context.Context) *DispatchScope {
	if ctx == nil {
		return nil
	}
	if scope, ok := ctx.Value(dispatchScopeKey{}).(DispatchScope); ok {
		return &scope
	}
	return nil
}

// IsNestedDispatch 判断本次派发是否嵌套在另一个委派运行里。
// 两个信号都算：环境作用域覆盖运行内工具调用，显式 parentContext 覆盖直接传入父上下文的调用方。
func IsNestedDispatch(ctx context.Context, parentContext *AgentRunContext) bool {
	if CurrentDispatchScope(ctx) != nil {
		return true
	}
	return parentContext != nil && parentContext.DelegationDepth > 0
}

// POWER_POLICY_CACHE_TTL_MS 是采样电源状态复用的时长。
const POWER_POLICY_CACHE_TTL_MS int64 = 60_000

// PowerPolicyRuntimeDeps 是可注入的电源策略采样依赖。
type PowerPolicyRuntimeDeps struct {
	GetPowerState func() (util.PowerState, error)
	Now           func() int64
	Warn          func(message string)
	CacheTtlMs    *int64
	PolicyOptions *util.PowerPolicyOptions
}

var (
	powerMu             sync.Mutex
	runtimeDeps         PowerPolicyRuntimeDeps
	cachedPowerPolicy   util.PowerPolicy
	lastPowerSampleAt   *int64
	powerSampleInFlight chan struct{}
	powerSampleResult   util.PowerPolicy
	powerSampleErr      error
	warnedPowerLevel    string
)

func init() {
	cachedPowerPolicy = util.ResolvePowerPolicy(nil)
}

func currentTime() int64 {
	powerMu.Lock()
	now := runtimeDeps.Now
	powerMu.Unlock()
	if now != nil {
		return now()
	}
	return utilNowMillis()
}

func applyPowerPolicyToLimiters(policy util.PowerPolicy) {
	teamBase := GetTeamMemberBaseConcurrencyLimit()
	teamCap := policy.EffectiveConcurrency(teamBase)
	// 上限等于基础值是空操作：清掉覆盖项，电量恢复后限制器自然复原。
	if teamCap < teamBase {
		SetTeamMemberConcurrencyCap(&teamCap)
	} else {
		SetTeamMemberConcurrencyCap(nil)
	}
	subagentBase := GetSubagentBaseConcurrencyLimit()
	subagentCap := policy.EffectiveConcurrency(subagentBase)
	if subagentCap < subagentBase {
		SetSubagentConcurrencyCap(&subagentCap)
	} else {
		SetSubagentConcurrencyCap(nil)
	}
	powerMu.Lock()
	cachedPowerPolicy = policy
	powerMu.Unlock()
}

func emitPowerWarning(policy util.PowerPolicy, percent *float64) {
	powerMu.Lock()
	defer powerMu.Unlock()
	if policy.Level == util.PowerPolicyNormal {
		// 重新武装一次性提醒，等待下一次低电量穿越。
		warnedPowerLevel = ""
		return
	}
	if policy.Level != util.PowerPolicyLow && policy.Level != util.PowerPolicyCritical {
		return
	}
	level := string(policy.Level)
	if warnedPowerLevel == level {
		return
	}
	warnedPowerLevel = level
	displayPercent := "?"
	if percent != nil {
		displayPercent = formatJSFloat(*percent)
	}
	key := "power.lowBatteryWarning"
	if policy.Level == util.PowerPolicyCritical {
		key = "power.criticalBatteryWarning"
	}
	message := i18n.T(key, map[string]any{"percent": displayPercent})
	warn := runtimeDeps.Warn
	if warn == nil {
		warn = func(line string) { fmt.Fprintln(os.Stderr, line) }
	}
	func() {
		defer func() { _ = recover() }()
		warn(message)
	}()
}

func samplePowerPolicy() util.PowerPolicy {
	powerMu.Lock()
	getState := runtimeDeps.GetPowerState
	options := runtimeDeps.PolicyOptions
	powerMu.Unlock()
	var state *util.PowerState
	if getState != nil {
		if sampled, err := getState(); err == nil {
			state = &sampled
		}
	} else {
		sampled := util.GetPowerState(util.PowerStateDeps{})
		state = &sampled
	}
	var policy util.PowerPolicy
	if options != nil {
		policy = util.ResolvePowerPolicy(state, *options)
	} else {
		policy = util.ResolvePowerPolicy(state)
	}
	applyPowerPolicyToLimiters(policy)
	var percent *float64
	if state != nil {
		percent = state.Percent
	}
	emitPowerWarning(policy, percent)
	now := currentTime()
	powerMu.Lock()
	lastPowerSampleAt = &now
	powerMu.Unlock()
	return policy
}

// EnsurePowerPolicyApplied 每个缓存窗口最多采样一次电源状态，并把策略应用到两个并发限制器。
// 最外层派发共享进行中的采样；失败时按未降级策略处理。
func EnsurePowerPolicyApplied() util.PowerPolicy {
	powerMu.Lock()
	ttl := POWER_POLICY_CACHE_TTL_MS
	if runtimeDeps.CacheTtlMs != nil {
		ttl = *runtimeDeps.CacheTtlMs
	}
	now := utilNowMillis()
	if runtimeDeps.Now != nil {
		now = runtimeDeps.Now()
	}
	if lastPowerSampleAt != nil && now >= *lastPowerSampleAt && now-*lastPowerSampleAt < ttl {
		policy := cachedPowerPolicy
		powerMu.Unlock()
		return policy
	}
	if powerSampleInFlight != nil {
		ch := powerSampleInFlight
		powerMu.Unlock()
		<-ch
		powerMu.Lock()
		policy := powerSampleResult
		powerMu.Unlock()
		return policy
	}
	ch := make(chan struct{})
	powerSampleInFlight = ch
	powerMu.Unlock()
	policy := samplePowerPolicy()
	powerMu.Lock()
	powerSampleResult = policy
	powerSampleInFlight = nil
	close(ch)
	powerMu.Unlock()
	return policy
}

// GetCachedPowerPolicy 返回最近一次采样的策略（或未降级默认值）。
func GetCachedPowerPolicy() util.PowerPolicy {
	powerMu.Lock()
	defer powerMu.Unlock()
	return cachedPowerPolicy
}

// ConfigurePowerPolicyRuntime 替换采样依赖并清空缓存与一次性警告闩锁，同时恢复两个限制器。
func ConfigurePowerPolicyRuntime(deps *PowerPolicyRuntimeDeps) {
	powerMu.Lock()
	if deps == nil {
		runtimeDeps = PowerPolicyRuntimeDeps{}
	} else {
		runtimeDeps = *deps
	}
	lastPowerSampleAt = nil
	powerSampleInFlight = nil
	warnedPowerLevel = ""
	powerMu.Unlock()
	applyPowerPolicyToLimiters(util.ResolvePowerPolicy(nil))
}

// ResetPowerPolicyRuntime 是测试缝：恢复生产采样默认值与干净的限制器。
func ResetPowerPolicyRuntime() {
	ConfigurePowerPolicyRuntime(nil)
}

// ApplyPowerPolicyBeforeDispatch 在排队前为最外层派发采样并应用电池策略；
// 嵌套派发继承最外层已应用的上限，跳过 OS 探测。
func ApplyPowerPolicyBeforeDispatch(ctx context.Context, parentContext *AgentRunContext) *util.PowerPolicy {
	if IsNestedDispatch(ctx, parentContext) {
		return nil
	}
	policy := EnsurePowerPolicyApplied()
	return &policy
}

// AcquireGlobalSlotForDispatch 为最外层派发取得一个全局并发名额；嵌套派发立即返回 false（不占名额，也无需释放）。
// 这是全局上限的死锁保护：团队 lead 整轮持有全局名额，如果成员也排全局名额，
// 满额时成员会卡在只有 lead 结束才释放的名额后面，而 lead 正在等成员。
func AcquireGlobalSlotForDispatch(ctx context.Context, parentContext *AgentRunContext, signal context.Context) (bool, error) {
	if IsNestedDispatch(ctx, parentContext) {
		return false, nil
	}
	if signal == nil {
		signal = ctx
	}
	if err := AcquireSubagentSlot(signal); err != nil {
		return false, err
	}
	return true, nil
}

func utilNowMillis() int64 { return time.Now().UnixMilli() }

func formatJSFloat(value float64) string {
	if value == float64(int64(value)) {
		return strconv.FormatInt(int64(value), 10)
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}
