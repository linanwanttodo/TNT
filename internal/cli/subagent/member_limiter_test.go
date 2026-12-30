// 文件用途：子代理并发限制器测试（1:1 翻译自 memberLimiter.test.ts）：团队
// 成员与全局子代理并发上限、FIFO 排队、失败释放、排队取消、环境变量解析，
// 以及嵌套派发不占全局名额。
//
// 来源：extensions/cli/src/subagent/memberLimiter.test.ts
package subagent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

func waitForLimiterTest(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func TestTeamMemberConcurrencyRunsNoMoreThanConfigured(t *testing.T) {
	subagent.ResetTeamMemberLimiter(2)
	t.Cleanup(func() { subagent.ResetTeamMemberLimiter() })
	var mu sync.Mutex
	running := 0
	peak := 0
	gates := make([]chan struct{}, 5)
	for i := range gates {
		gates[i] = make(chan struct{})
	}
	var wg sync.WaitGroup
	for _, gate := range gates {
		wg.Add(1)
		go func(gate chan struct{}) {
			defer wg.Done()
			_ = subagent.WithTeamMemberSlot(context.Background(), func() error {
				mu.Lock()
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
		return running == 2
	})
	for _, gate := range gates {
		close(gate)
	}
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if peak != 2 {
		t.Fatalf("peak = %d", peak)
	}
	if got := subagent.GetActiveTeamMemberCount(); got != 0 {
		t.Fatalf("active = %d", got)
	}
}

func TestTeamMemberConcurrencyQueuesInArrivalOrder(t *testing.T) {
	subagent.ResetTeamMemberLimiter(1)
	t.Cleanup(func() { subagent.ResetTeamMemberLimiter() })
	var mu sync.Mutex
	order := []string{}
	first := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = subagent.WithTeamMemberSlot(context.Background(), func() error {
			mu.Lock()
			order = append(order, "a-start")
			mu.Unlock()
			<-first
			mu.Lock()
			order = append(order, "a-end")
			mu.Unlock()
			return nil
		})
	}()
	waitForLimiterTest(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(order) == 1 && order[0] == "a-start"
	})
	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = subagent.WithTeamMemberSlot(context.Background(), func() error {
			mu.Lock()
			order = append(order, "b-start")
			mu.Unlock()
			return nil
		})
	}()
	time.Sleep(10 * time.Millisecond)
	go func() {
		defer wg.Done()
		_ = subagent.WithTeamMemberSlot(context.Background(), func() error {
			mu.Lock()
			order = append(order, "c-start")
			mu.Unlock()
			return nil
		})
	}()
	time.Sleep(10 * time.Millisecond)
	close(first)
	wg.Wait()
	want := []string{"a-start", "a-end", "b-start", "c-start"}
	if len(order) != len(want) {
		t.Fatalf("order = %v", order)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order = %v, want %v", order, want)
		}
	}
}

func TestTeamMemberConcurrencyReleasesSlotOnFailure(t *testing.T) {
	subagent.ResetTeamMemberLimiter(1)
	t.Cleanup(func() { subagent.ResetTeamMemberLimiter() })
	err := subagent.WithTeamMemberSlot(context.Background(), func() error {
		return errors.New("member failed")
	})
	if err == nil || err.Error() != "member failed" {
		t.Fatalf("err = %v", err)
	}
	ran := ""
	if err := subagent.WithTeamMemberSlot(context.Background(), func() error {
		ran = "next"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if ran != "next" {
		t.Fatalf("ran = %q", ran)
	}
	if got := subagent.GetActiveTeamMemberCount(); got != 0 {
		t.Fatalf("active = %d", got)
	}
}

func TestQueuedDispatchCancellationRejectsAlreadyAborted(t *testing.T) {
	subagent.ResetTeamMemberLimiter(2)
	t.Cleanup(func() { subagent.ResetTeamMemberLimiter() })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := subagent.AcquireTeamMemberSlot(ctx)
	if err == nil || !strings.Contains(err.Error(), "cancelled by the user") {
		t.Fatalf("err = %v", err)
	}
	if got := subagent.GetActiveTeamMemberCount(); got != 0 {
		t.Fatalf("active = %d", got)
	}
}

func TestQueuedDispatchCancellationLeavesFIFOClean(t *testing.T) {
	subagent.ResetTeamMemberLimiter(1)
	t.Cleanup(func() { subagent.ResetTeamMemberLimiter() })
	if err := subagent.AcquireTeamMemberSlot(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- subagent.AcquireTeamMemberSlot(ctx) }()
	time.Sleep(10 * time.Millisecond)
	cancel()
	err := <-result
	if err == nil || !strings.Contains(err.Error(), "cancelled by the user") {
		t.Fatalf("err = %v", err)
	}
	subagent.ReleaseTeamMemberSlot()
	if got := subagent.GetActiveTeamMemberCount(); got != 0 {
		t.Fatalf("active = %d", got)
	}
}

func TestQueuedDispatchReleasedBeforeAbortResolves(t *testing.T) {
	subagent.ResetTeamMemberLimiter(1)
	t.Cleanup(func() { subagent.ResetTeamMemberLimiter() })
	if err := subagent.AcquireTeamMemberSlot(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- subagent.AcquireTeamMemberSlot(ctx) }()
	time.Sleep(10 * time.Millisecond)
	subagent.ReleaseTeamMemberSlot()
	waitForLimiterTest(t, func() bool { return len(result) == 1 })
	cancel()
	if err := <-result; err != nil {
		t.Fatalf("queued acquire err = %v", err)
	}
	if got := subagent.GetActiveTeamMemberCount(); got != 1 {
		t.Fatalf("active after transfer = %d", got)
	}
	subagent.ReleaseTeamMemberSlot()
	if got := subagent.GetActiveTeamMemberCount(); got != 0 {
		t.Fatalf("active = %d", got)
	}
}

func TestGlobalSubagentConcurrencyRunsNoMoreThanConfigured(t *testing.T) {
	subagent.ResetSubagentLimiter(2)
	t.Cleanup(func() { subagent.ResetSubagentLimiter(subagent.DEFAULT_SUBAGENT_CONCURRENCY) })
	var mu sync.Mutex
	running := 0
	peak := 0
	gates := make([]chan struct{}, 5)
	for i := range gates {
		gates[i] = make(chan struct{})
	}
	var wg sync.WaitGroup
	for _, gate := range gates {
		wg.Add(1)
		go func(gate chan struct{}) {
			defer wg.Done()
			_ = subagent.WithSubagentSlot(context.Background(), func() error {
				mu.Lock()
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
	// 等 5 个 goroutine 全部到达：goroutine 启动时机不确定，只看 running==2 会提前断言 queued。
	waitForLimiterTest(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return running == 2 && subagent.GetQueuedSubagentCount() == 3
	})
	if got := subagent.GetActiveSubagentCount(); got != 2 {
		t.Fatalf("active = %d", got)
	}
	if got := subagent.GetQueuedSubagentCount(); got != 3 {
		t.Fatalf("queued = %d", got)
	}
	for _, gate := range gates {
		close(gate)
	}
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if peak != 2 {
		t.Fatalf("peak = %d", peak)
	}
	if got := subagent.GetActiveSubagentCount(); got != 0 {
		t.Fatalf("active = %d", got)
	}
	if got := subagent.GetQueuedSubagentCount(); got != 0 {
		t.Fatalf("queued = %d", got)
	}
}

func TestGlobalSubagentConcurrencyCancelsQueuedOutermost(t *testing.T) {
	subagent.ResetSubagentLimiter(1)
	t.Cleanup(func() { subagent.ResetSubagentLimiter(subagent.DEFAULT_SUBAGENT_CONCURRENCY) })
	if err := subagent.AcquireSubagentSlot(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- subagent.AcquireSubagentSlot(ctx) }()
	waitForLimiterTest(t, func() bool { return subagent.GetQueuedSubagentCount() == 1 })
	cancel()
	err := <-result
	if err == nil || !strings.Contains(err.Error(), "cancelled by the user while waiting for a subagent slot") {
		t.Fatalf("err = %v", err)
	}
	subagent.ReleaseSubagentSlot()
	if got := subagent.GetActiveSubagentCount(); got != 0 {
		t.Fatalf("active = %d", got)
	}
	if got := subagent.GetQueuedSubagentCount(); got != 0 {
		t.Fatalf("queued = %d", got)
	}
}

func TestSubagentConcurrencyLimitFromEnvironment(t *testing.T) {
	t.Cleanup(func() { subagent.ResetSubagentLimiter(subagent.DEFAULT_SUBAGENT_CONCURRENCY) })
	strPtr := func(value string) *string { return &value }
	if got := subagent.ResolveSubagentConcurrencyLimit(nil); got != subagent.DEFAULT_SUBAGENT_CONCURRENCY {
		t.Fatalf("nil = %d", got)
	}
	if got := subagent.ResolveSubagentConcurrencyLimit(strPtr("")); got != subagent.DEFAULT_SUBAGENT_CONCURRENCY {
		t.Fatalf("empty = %d", got)
	}
	if got := subagent.ResolveSubagentConcurrencyLimit(strPtr("3")); got != 3 {
		t.Fatalf("3 = %d", got)
	}
	if got := subagent.ResolveSubagentConcurrencyLimit(strPtr(" 16 ")); got != 16 {
		t.Fatalf("16 = %d", got)
	}
	for _, bad := range []string{"0", "-2", "2.5", "many", "NaN"} {
		if got := subagent.ResolveSubagentConcurrencyLimit(strPtr(bad)); got != subagent.DEFAULT_SUBAGENT_CONCURRENCY {
			t.Fatalf("%q = %d", bad, got)
		}
	}
	t.Setenv("TNT_SUBAGENT_CONCURRENCY", "5")
	subagent.ResetSubagentLimiter()
	if got := subagent.GetSubagentConcurrencyLimit(); got != 5 {
		t.Fatalf("limit = %d", got)
	}
	t.Setenv("TNT_SUBAGENT_CONCURRENCY", "bogus")
	subagent.ResetSubagentLimiter()
	if got := subagent.GetSubagentConcurrencyLimit(); got != subagent.DEFAULT_SUBAGENT_CONCURRENCY {
		t.Fatalf("limit = %d", got)
	}
}

func TestNestedDispatchSlotExemptionRunsWhileAllSlotsHeld(t *testing.T) {
	subagent.ResetSubagentLimiter(1)
	t.Cleanup(func() { subagent.ResetSubagentLimiter(subagent.DEFAULT_SUBAGENT_CONCURRENCY) })
	if err := subagent.AcquireSubagentSlot(context.Background()); err != nil {
		t.Fatal(err)
	}
	nestedContext := &subagent.AgentRunContext{DelegationDepth: 1}
	held := true
	var heldErr error
	subagent.RunInDispatchScope(context.Background(), subagent.DispatchScope{
		Context:            nestedContext,
		MaxDelegationDepth: 2,
	}, func(ctx context.Context) {
		held, heldErr = subagent.AcquireGlobalSlotForDispatch(ctx, nil, nil)
	})
	if heldErr != nil {
		t.Fatal(heldErr)
	}
	if held {
		t.Fatal("nested dispatch took a global slot")
	}
	if got := subagent.GetActiveSubagentCount(); got != 1 {
		t.Fatalf("active = %d", got)
	}
	if got := subagent.GetQueuedSubagentCount(); got != 0 {
		t.Fatalf("queued = %d", got)
	}
	explicit, err := subagent.AcquireGlobalSlotForDispatch(context.Background(), nestedContext, nil)
	if err != nil || explicit {
		t.Fatalf("explicit nested = (%v, %v)", explicit, err)
	}
	subagent.ReleaseSubagentSlot()
	if got := subagent.GetActiveSubagentCount(); got != 0 {
		t.Fatalf("active = %d", got)
	}
}

func TestNestedDispatchSlotExemptionQueuesOutermostBehindCeiling(t *testing.T) {
	subagent.ResetSubagentLimiter(1)
	t.Cleanup(func() { subagent.ResetSubagentLimiter(subagent.DEFAULT_SUBAGENT_CONCURRENCY) })
	if err := subagent.AcquireSubagentSlot(context.Background()); err != nil {
		t.Fatal(err)
	}
	acquired := false
	done := make(chan struct{})
	go func() {
		held, err := subagent.AcquireGlobalSlotForDispatch(context.Background(), nil, nil)
		if err == nil {
			acquired = held
		}
		close(done)
	}()
	waitForLimiterTest(t, func() bool { return subagent.GetQueuedSubagentCount() == 1 })
	if acquired {
		t.Fatal("queued dispatch already acquired")
	}
	subagent.ReleaseSubagentSlot()
	<-done
	if !acquired {
		t.Fatal("queued dispatch did not acquire")
	}
	subagent.ReleaseSubagentSlot()
	if got := subagent.GetActiveSubagentCount(); got != 0 {
		t.Fatalf("active = %d", got)
	}
}
