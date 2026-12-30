// 文件用途：电源策略采样与动态并发上限测试（1:1 翻译自 powerPolicy.test.ts）：
// 缓存窗口、最外层派发才采样、低电量压低全局与团队上限并在恢复供电后复原、
// 上限低于活动数时让活动名额自然结束、排队取消、动态上限清除、一次性提醒与
// 未知/探测失败不降级。
//
// 来源：extensions/cli/src/subagent/powerPolicy.test.ts
package subagent

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/subagent"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func powerStatePtr(percent float64) *float64 { return &percent }
func boolStatePtr(value bool) *bool          { return &value }

func lowBatteryState() util.PowerState {
	return util.PowerState{
		Percent:  powerStatePtr(20),
		Charging: boolStatePtr(false),
		Plugged:  boolStatePtr(false),
		Source:   "battery",
	}
}

func criticalBatteryState() util.PowerState {
	return util.PowerState{
		Percent:  powerStatePtr(10),
		Charging: boolStatePtr(false),
		Plugged:  boolStatePtr(false),
		Source:   "battery",
	}
}

func acPowerState() util.PowerState {
	return util.PowerState{
		Percent:  powerStatePtr(80),
		Charging: boolStatePtr(true),
		Plugged:  boolStatePtr(true),
		Source:   "ac",
	}
}

func unknownPowerState() util.PowerState {
	return util.PowerState{Source: "unknown"}
}

func resetPowerPolicyTest(t *testing.T) {
	t.Helper()
	subagent.ResetTeamMemberLimiter()
	subagent.ResetSubagentLimiter(subagent.DEFAULT_SUBAGENT_CONCURRENCY)
	subagent.ResetPowerPolicyRuntime()
	t.Cleanup(func() {
		subagent.ResetTeamMemberLimiter()
		subagent.ResetSubagentLimiter(subagent.DEFAULT_SUBAGENT_CONCURRENCY)
		subagent.ResetPowerPolicyRuntime()
	})
}

func TestPowerPolicyCachesSampleForWindow(t *testing.T) {
	resetPowerPolicyTest(t)
	now := int64(10_000)
	calls := 0
	warns := 0
	subagent.ConfigurePowerPolicyRuntime(&subagent.PowerPolicyRuntimeDeps{
		GetPowerState: func() (util.PowerState, error) {
			calls++
			return lowBatteryState(), nil
		},
		Now:  func() int64 { return now },
		Warn: func(string) { warns++ },
	})
	subagent.EnsurePowerPolicyApplied()
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}
	if got := subagent.GetCachedPowerPolicy().Level; got != util.PowerPolicyLow {
		t.Fatalf("level = %s", got)
	}
	if got := subagent.GetSubagentConcurrencyLimit(); got != 2 {
		t.Fatalf("subagent limit = %d", got)
	}
	if got := subagent.GetTeamMemberConcurrencyLimit(); got != 2 {
		t.Fatalf("team limit = %d", got)
	}
	if got := subagent.GetSubagentBaseConcurrencyLimit(); got != subagent.DEFAULT_SUBAGENT_CONCURRENCY {
		t.Fatalf("subagent base = %d", got)
	}
	if got := subagent.GetTeamMemberBaseConcurrencyLimit(); got != subagent.MAX_CONCURRENT_TEAM_MEMBERS {
		t.Fatalf("team base = %d", got)
	}
	if warns != 1 {
		t.Fatalf("warns = %d", warns)
	}
	now += subagent.POWER_POLICY_CACHE_TTL_MS - 1
	subagent.EnsurePowerPolicyApplied()
	if calls != 1 || warns != 1 {
		t.Fatalf("calls=%d warns=%d", calls, warns)
	}
	now++
	subagent.EnsurePowerPolicyApplied()
	if calls != 2 || warns != 1 {
		t.Fatalf("calls=%d warns=%d", calls, warns)
	}
}

func TestPowerPolicySamplesOutermostAndSkipsNested(t *testing.T) {
	resetPowerPolicyTest(t)
	calls := 0
	subagent.ConfigurePowerPolicyRuntime(&subagent.PowerPolicyRuntimeDeps{
		GetPowerState: func() (util.PowerState, error) {
			calls++
			return lowBatteryState(), nil
		},
		Now:  func() int64 { return 0 },
		Warn: func(string) {},
	})
	subagent.ApplyPowerPolicyBeforeDispatch(context.Background(), nil)
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}
	if got := subagent.GetSubagentConcurrencyLimit(); got != 2 {
		t.Fatalf("limit = %d", got)
	}
	nestedContext := &subagent.AgentRunContext{DelegationDepth: 1}
	subagent.RunInDispatchScope(context.Background(), subagent.DispatchScope{
		Context:            nestedContext,
		MaxDelegationDepth: 2,
	}, func(ctx context.Context) {
		subagent.ApplyPowerPolicyBeforeDispatch(ctx, nil)
		held, err := subagent.AcquireGlobalSlotForDispatch(ctx, nil, nil)
		if err != nil || held {
			t.Fatalf("nested acquire = (%v, %v)", held, err)
		}
	})
	if calls != 1 {
		t.Fatalf("nested sampled power: calls=%d", calls)
	}
	if got := subagent.GetActiveSubagentCount(); got != 0 {
		t.Fatalf("active = %d", got)
	}
	if got := subagent.GetQueuedSubagentCount(); got != 0 {
		t.Fatalf("queued = %d", got)
	}
}

func TestPowerPolicyCapsGlobalSlotsAndRestoresAfterNormalPower(t *testing.T) {
	resetPowerPolicyTest(t)
	state := lowBatteryState()
	now := int64(0)
	subagent.ConfigurePowerPolicyRuntime(&subagent.PowerPolicyRuntimeDeps{
		GetPowerState: func() (util.PowerState, error) { return state, nil },
		Now:           func() int64 { return now },
		Warn:          func(string) {},
	})
	subagent.ResetSubagentLimiter(4)
	subagent.ApplyPowerPolicyBeforeDispatch(context.Background(), nil)
	if got := subagent.GetSubagentConcurrencyLimit(); got != 2 {
		t.Fatalf("limit = %d", got)
	}
	if _, err := subagent.AcquireGlobalSlotForDispatch(context.Background(), nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := subagent.AcquireSubagentSlot(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := subagent.GetActiveSubagentCount(); got != 2 {
		t.Fatalf("active = %d", got)
	}
	queuedDone := make(chan struct{})
	go func() {
		_, _ = subagent.AcquireGlobalSlotForDispatch(context.Background(), nil, nil)
		close(queuedDone)
	}()
	waitForLimiterTest(t, func() bool { return subagent.GetQueuedSubagentCount() == 1 })
	state = acPowerState()
	now = subagent.POWER_POLICY_CACHE_TTL_MS
	subagent.ApplyPowerPolicyBeforeDispatch(context.Background(), nil)
	if got := subagent.GetSubagentConcurrencyLimit(); got != 4 {
		t.Fatalf("limit after normal = %d", got)
	}
	<-queuedDone
	if got := subagent.GetActiveSubagentCount(); got != 3 {
		t.Fatalf("active = %d", got)
	}
	subagent.ReleaseSubagentSlot()
	subagent.ReleaseSubagentSlot()
	subagent.ReleaseSubagentSlot()
	if got := subagent.GetActiveSubagentCount(); got != 0 {
		t.Fatalf("active = %d", got)
	}
}

func TestPowerPolicyCapsTeamMemberSlotsAndRestoresAfterNormalPower(t *testing.T) {
	resetPowerPolicyTest(t)
	state := lowBatteryState()
	now := int64(0)
	warns := 0
	subagent.ConfigurePowerPolicyRuntime(&subagent.PowerPolicyRuntimeDeps{
		GetPowerState: func() (util.PowerState, error) { return state, nil },
		Now:           func() int64 { return now },
		Warn:          func(string) { warns++ },
	})
	subagent.ApplyPowerPolicyBeforeDispatch(context.Background(), nil)
	if got := subagent.GetTeamMemberConcurrencyLimit(); got != 2 {
		t.Fatalf("limit = %d", got)
	}
	var mu sync.Mutex
	running, peak, started := 0, 0, 0
	gates := []chan struct{}{make(chan struct{}), make(chan struct{}), make(chan struct{})}
	var wg sync.WaitGroup
	for _, gate := range gates {
		wg.Add(1)
		go func(gate chan struct{}) {
			defer wg.Done()
			_ = subagent.WithTeamMemberSlot(context.Background(), func() error {
				mu.Lock()
				started++
				running++
				if running > peak {
					peak = running
				}
				mu.Unlock()
				<-gate
				mu.Lock()
				running--
				mu.Unlock()
				return nil
			})
		}(gate)
	}
	waitForLimiterTest(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return started == 2
	})
	if got := subagent.GetActiveTeamMemberCount(); got != 2 {
		t.Fatalf("active = %d", got)
	}
	state = acPowerState()
	now = subagent.POWER_POLICY_CACHE_TTL_MS
	subagent.ApplyPowerPolicyBeforeDispatch(context.Background(), nil)
	if got := subagent.GetTeamMemberConcurrencyLimit(); got != subagent.MAX_CONCURRENT_TEAM_MEMBERS {
		t.Fatalf("limit = %d", got)
	}
	waitForLimiterTest(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return started == 3
	})
	mu.Lock()
	if peak != 3 {
		t.Fatalf("peak = %d", peak)
	}
	mu.Unlock()
	if warns != 1 {
		t.Fatalf("warns = %d", warns)
	}
	for _, gate := range gates {
		close(gate)
	}
	wg.Wait()
	if got := subagent.GetActiveTeamMemberCount(); got != 0 {
		t.Fatalf("active = %d", got)
	}
}

func TestPowerPolicyLetsActiveSlotsFinishWhenCapDrops(t *testing.T) {
	resetPowerPolicyTest(t)
	subagent.ResetTeamMemberLimiter(6)
	state := acPowerState()
	subagent.ConfigurePowerPolicyRuntime(&subagent.PowerPolicyRuntimeDeps{
		GetPowerState: func() (util.PowerState, error) { return state, nil },
		Now:           func() int64 { return 0 },
		Warn:          func(string) {},
	})
	var mu sync.Mutex
	running, started := 0, 0
	gates := []chan struct{}{make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})}
	var wg sync.WaitGroup
	for _, gate := range gates {
		wg.Add(1)
		go func(gate chan struct{}) {
			defer wg.Done()
			_ = subagent.WithTeamMemberSlot(context.Background(), func() error {
				mu.Lock()
				started++
				running++
				mu.Unlock()
				<-gate
				mu.Lock()
				running--
				mu.Unlock()
				return nil
			})
		}(gate)
	}
	waitForLimiterTest(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return started == 4 && running == 4
	})
	state = lowBatteryState()
	subagent.ApplyPowerPolicyBeforeDispatch(context.Background(), nil)
	if got := subagent.GetTeamMemberConcurrencyLimit(); got != 2 {
		t.Fatalf("limit = %d", got)
	}
	mu.Lock()
	if running != 4 {
		t.Fatalf("running = %d", running)
	}
	mu.Unlock()
	fifthStarted := false
	fifthGate := make(chan struct{})
	fifthDone := make(chan struct{})
	go func() {
		defer close(fifthDone)
		_ = subagent.WithTeamMemberSlot(context.Background(), func() error {
			mu.Lock()
			fifthStarted = true
			running++
			mu.Unlock()
			<-fifthGate
			mu.Lock()
			running--
			mu.Unlock()
			return nil
		})
	}()
	time.Sleep(20 * time.Millisecond)
	mu.Lock()
	if fifthStarted {
		t.Fatal("fifth started while at cap")
	}
	mu.Unlock()
	close(gates[0])
	waitForLimiterTest(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return running == 3
	})
	mu.Lock()
	if fifthStarted {
		t.Fatal("fifth started after first release")
	}
	mu.Unlock()
	close(gates[1])
	waitForLimiterTest(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return running == 2
	})
	mu.Lock()
	if fifthStarted {
		t.Fatal("fifth started at cap")
	}
	mu.Unlock()
	close(gates[2])
	waitForLimiterTest(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return fifthStarted
	})
	close(gates[3])
	close(fifthGate)
	wg.Wait()
	<-fifthDone
	if got := subagent.GetActiveTeamMemberCount(); got != 0 {
		t.Fatalf("active = %d", got)
	}
}

func TestPowerPolicyKeepsAbortCancellationUnderCap(t *testing.T) {
	resetPowerPolicyTest(t)
	subagent.ConfigurePowerPolicyRuntime(&subagent.PowerPolicyRuntimeDeps{
		GetPowerState: func() (util.PowerState, error) { return lowBatteryState(), nil },
		Now:           func() int64 { return 0 },
		Warn:          func(string) {},
	})
	subagent.ApplyPowerPolicyBeforeDispatch(context.Background(), nil)
	if got := subagent.GetTeamMemberConcurrencyLimit(); got != 2 {
		t.Fatalf("limit = %d", got)
	}
	if err := subagent.AcquireTeamMemberSlot(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := subagent.AcquireTeamMemberSlot(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- subagent.AcquireTeamMemberSlot(ctx) }()
	time.Sleep(10 * time.Millisecond)
	cancel()
	err := <-result
	if err == nil || !strings.Contains(err.Error(), "cancelled by the user while waiting for a member slot") {
		t.Fatalf("err = %v", err)
	}
	subagent.ReleaseTeamMemberSlot()
	subagent.ReleaseTeamMemberSlot()
	if got := subagent.GetActiveTeamMemberCount(); got != 0 {
		t.Fatalf("active = %d", got)
	}
	next := ""
	if err := subagent.WithTeamMemberSlot(context.Background(), func() error {
		next = "ok"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if next != "ok" {
		t.Fatalf("next = %q", next)
	}
}

func TestPowerPolicyRestoresBaseLimitsWhenDynamicCapCleared(t *testing.T) {
	resetPowerPolicyTest(t)
	subagent.ResetTeamMemberLimiter(5)
	subagent.ResetSubagentLimiter(7)
	two := 2
	subagent.SetTeamMemberConcurrencyCap(&two)
	subagent.SetSubagentConcurrencyCap(&two)
	if got := subagent.GetTeamMemberConcurrencyLimit(); got != 2 {
		t.Fatalf("team limit = %d", got)
	}
	if got := subagent.GetSubagentConcurrencyLimit(); got != 2 {
		t.Fatalf("subagent limit = %d", got)
	}
	subagent.SetTeamMemberConcurrencyCap(nil)
	subagent.SetSubagentConcurrencyCap(nil)
	if got := subagent.GetTeamMemberConcurrencyLimit(); got != 5 {
		t.Fatalf("team limit = %d", got)
	}
	if got := subagent.GetSubagentConcurrencyLimit(); got != 7 {
		t.Fatalf("subagent limit = %d", got)
	}
	if got := subagent.GetTeamMemberBaseConcurrencyLimit(); got != 5 {
		t.Fatalf("team base = %d", got)
	}
	if got := subagent.GetSubagentBaseConcurrencyLimit(); got != 7 {
		t.Fatalf("subagent base = %d", got)
	}
}

func captureStderr(t *testing.T) func() string {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stderr
	os.Stderr = writer
	done := make(chan string, 1)
	go func() {
		raw, _ := io.ReadAll(reader)
		done <- string(raw)
	}()
	return func() string {
		os.Stderr = original
		_ = writer.Close()
		return <-done
	}
}

func TestPowerPolicyWarnsOncePerLowCrossingByDefault(t *testing.T) {
	resetPowerPolicyTest(t)
	restore := captureStderr(t)
	state := lowBatteryState()
	now := int64(0)
	subagent.ConfigurePowerPolicyRuntime(&subagent.PowerPolicyRuntimeDeps{
		GetPowerState: func() (util.PowerState, error) { return state, nil },
		Now:           func() int64 { return now },
	})
	subagent.EnsurePowerPolicyApplied()
	subagent.EnsurePowerPolicyApplied()
	now += subagent.POWER_POLICY_CACHE_TTL_MS
	subagent.EnsurePowerPolicyApplied()
	first := restore()
	if strings.Count(first, "Battery low") != 1 {
		t.Fatalf("low warnings = %q", first)
	}
	if !strings.Contains(first, "20%") || !strings.Contains(strings.ToLower(first), "plug in") {
		t.Fatalf("low warning = %q", first)
	}

	restore = captureStderr(t)
	state = acPowerState()
	now += subagent.POWER_POLICY_CACHE_TTL_MS
	subagent.EnsurePowerPolicyApplied()
	state = criticalBatteryState()
	now += subagent.POWER_POLICY_CACHE_TTL_MS
	subagent.EnsurePowerPolicyApplied()
	second := restore()
	if strings.Count(second, "Battery critical") != 1 {
		t.Fatalf("critical warnings = %q", second)
	}
	if !strings.Contains(strings.ToLower(second), "critical") || !strings.Contains(strings.ToLower(second), "plug in") {
		t.Fatalf("critical warning = %q", second)
	}
}

func TestPowerPolicyDoesNothingForUnknownPower(t *testing.T) {
	resetPowerPolicyTest(t)
	warns := 0
	subagent.ConfigurePowerPolicyRuntime(&subagent.PowerPolicyRuntimeDeps{
		GetPowerState: func() (util.PowerState, error) { return unknownPowerState(), nil },
		Warn:          func(string) { warns++ },
		Now:           func() int64 { return 0 },
	})
	subagent.ApplyPowerPolicyBeforeDispatch(context.Background(), nil)
	if got := subagent.GetCachedPowerPolicy().Level; got != util.PowerPolicyUnknown {
		t.Fatalf("level = %s", got)
	}
	if got := subagent.GetSubagentConcurrencyLimit(); got != subagent.DEFAULT_SUBAGENT_CONCURRENCY {
		t.Fatalf("subagent limit = %d", got)
	}
	if got := subagent.GetTeamMemberConcurrencyLimit(); got != subagent.MAX_CONCURRENT_TEAM_MEMBERS {
		t.Fatalf("team limit = %d", got)
	}
	if warns != 0 {
		t.Fatalf("warns = %d", warns)
	}
}

func TestPowerPolicyTreatsProbeFailureAsNonDegraded(t *testing.T) {
	resetPowerPolicyTest(t)
	warns := 0
	subagent.ConfigurePowerPolicyRuntime(&subagent.PowerPolicyRuntimeDeps{
		GetPowerState: func() (util.PowerState, error) { return util.PowerState{}, errors.New("probe failed") },
		Warn:          func(string) { warns++ },
		Now:           func() int64 { return 0 },
	})
	policy := subagent.EnsurePowerPolicyApplied()
	if policy.Level != util.PowerPolicyUnknown || policy.PauseHeavyTasks || policy.PauseAutonomousGoals {
		t.Fatalf("policy = %#v", policy)
	}
	if got := subagent.GetSubagentConcurrencyLimit(); got != subagent.DEFAULT_SUBAGENT_CONCURRENCY {
		t.Fatalf("subagent limit = %d", got)
	}
	if got := subagent.GetTeamMemberConcurrencyLimit(); got != subagent.MAX_CONCURRENT_TEAM_MEMBERS {
		t.Fatalf("team limit = %d", got)
	}
	if warns != 0 {
		t.Fatalf("warns = %d", warns)
	}
}
