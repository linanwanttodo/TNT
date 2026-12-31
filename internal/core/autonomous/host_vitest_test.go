// 宿主运行器的翻译测试（对应 TS core/autonomous/host.vitest.ts）。
//
// 来源：core/autonomous/host.vitest.ts
package autonomous

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/scheduled"
	coretest "github.com/linanwanttodo/TNT/internal/core/test"
)

func makeTestHost(store *AutonomousGoalStore, nowMs *int64, runGoal func(context.Context, AutonomousHeartbeatContext) (AutonomousRunResult, error), options ...hostOverride) *AutonomousGoalHost {
	owner := "test-owner"
	var getPower func() (AutonomousHostPowerPolicy, error) = func() (AutonomousHostPowerPolicy, error) {
		return AutonomousHostPowerPolicy{PauseAutonomousGoals: false}, nil
	}
	var onPower func(AutonomousHostPowerPolicy)
	dir := ""
	for _, override := range options {
		if override.owner != "" {
			owner = override.owner
		}
		if override.getPower != nil {
			getPower = override.getPower
		}
		if override.onPower != nil {
			onPower = override.onPower
		}
		if override.dir != "" {
			dir = override.dir
		}
	}
	var lock AutonomousGoalLock
	if dir != "" {
		lock = scheduled.NewSchedulerLock(dir)
	} else {
		lock = scheduled.NewSchedulerLock()
	}
	return NewAutonomousGoalHost(AutonomousGoalHostOptions{
		Store:          store,
		RunGoal:        runGoal,
		Lock:           lock,
		Owner:          owner,
		Now:            func() int64 { return *nowMs },
		TimeZone:       "UTC",
		GetPowerPolicy: getPower,
		OnPowerPaused:  onPower,
	})
}

type hostOverride struct {
	owner    string
	getPower func() (AutonomousHostPowerPolicy, error)
	onPower  func(AutonomousHostPowerPolicy)
	dir      string
}

func newHostTestStore(t *testing.T, nowMs *int64) (*AutonomousGoalStore, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := NewAutonomousGoalStore(AutonomousGoalStoreOptions{
		Dir:             dir,
		Now:             func() int64 { return *nowMs },
		IntervalMinutes: f64Ptr(20),
	})
	if err != nil {
		t.Fatal(err)
	}
	return store, dir
}

func runOneTick(t *testing.T, store *AutonomousGoalStore, nowMs *int64, dir string, runGoal func(context.Context, AutonomousHeartbeatContext) (AutonomousRunResult, error)) {
	t.Helper()
	before := goalsFingerprint(store)
	host := makeTestHost(store, nowMs, runGoal, hostOverride{dir: dir})
	if !host.Start() {
		t.Fatal("host.start() should return true")
	}
	// tick 在独立协程里跑，固定等待在慢机器上不够：轮询到目标状态被这次 tick 改过为止。
	deadline := time.Now().Add(3 * time.Second)
	for goalsFingerprint(store) == before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	host.Stop()
}

func goalsFingerprint(store *AutonomousGoalStore) string {
	parts := make([]string, 0)
	for _, goal := range store.ListGoals() {
		next := ""
		if goal.NextRunAt != nil {
			next = *goal.NextRunAt
		}
		// 只取 tick 结算后才会变的字段：Spent.Runs 在领取时就加了，会让轮询在运行结果落定前退出。
		parts = append(parts, fmt.Sprintf("%s|%s|%d|%s|%d|%v",
			goal.ID, goal.Status, goal.ConsecutiveFailures, next, goal.ConsecutiveNoProgress, goal.Blockers))
	}
	return strings.Join(parts, ";")
}

// 宿主首次 tick 在独立协程里执行，慢机器上固定等待不一定够，轮询到目标状态出现为止。
func waitForGoal(t *testing.T, store *AutonomousGoalStore, id string, ready func(*AutonomousGoal) bool) *AutonomousGoal {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		goal := store.GetGoal(id)
		if goal != nil && ready(goal) {
			return goal
		}
		if time.Now().After(deadline) {
			t.Fatalf("goal did not reach expected state: %+v", goal)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAutonomousHostCanRestartAfterStopAndRunTicksAgain(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store, dir := newHostTestStore(t, &nowMs)
	if _, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Restarted work",
		Detail:    "Should run after restart",
		Workspace: "/repo/a",
	}); err != nil {
		t.Fatal(err)
	}
	runs := int64(0)
	host := makeTestHost(store, &nowMs, func(ctx context.Context, c AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		runs++
		return AutonomousRunResult{Summary: "done", Progress: false}, nil
	}, hostOverride{dir: dir})
	if !host.Start() {
		t.Fatal("first start failed")
	}
	host.Stop()
	if !host.Start() {
		t.Fatal("second start failed")
	}
	// 首次 tick 在独立协程里执行，慢机器上 80ms 不一定够，最多等 3 秒。
	deadline := time.Now().Add(3 * time.Second)
	for runs <= 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	host.Stop()
	if runs <= 0 {
		t.Fatal("expected at least one run")
	}
}

func TestAutonomousHostRunsQueuedGoalRecordsProgressAndSchedulesNextRun(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store, dir := newHostTestStore(t, &nowMs)
	queuedStatus := "queued"
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Queued work",
		Detail:    "Finish after the active goal",
		Workspace: "/repo/a",
		Status:    &queuedStatus,
	})
	if err != nil {
		t.Fatal(err)
	}
	if goal.Status != GoalStatusQueued {
		t.Fatalf("goal status = %s", goal.Status)
	}
	var seen []AutonomousHeartbeatContext
	host := makeTestHost(store, &nowMs, func(ctx context.Context, c AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		seen = append(seen, c)
		return AutonomousRunResult{
			Summary:  "Ran the test suite",
			Evidence: []string{"npm test passed"},
			Progress: true,
			Tokens:   f64Ptr(50),
			CostUsd:  f64Ptr(0.01),
		}, nil
	}, hostOverride{dir: dir})
	if !host.Start() {
		t.Fatal("start failed")
	}
	// 心跳在后台协程里跑，轮询等到运行记录落库再停，避免回调刚返回就读到旧状态。
	var updated *AutonomousGoal
	coretest.WaitFor(t, 5*time.Second, "后台心跳完成一次运行", func() bool {
		goal := store.GetGoal(goal.ID)
		if goal == nil || goal.Spent.Runs < 1 || goal.NextRunAt == nil {
			goal = nil
			return false
		}
		updated = goal
		return true
	})
	host.Stop()
	if len(seen) != 1 {
		t.Fatalf("seen = %d", len(seen))
	}
	if seen[0].Goal.Status != GoalStatusActive || seen[0].RunNumber != 1 {
		t.Fatalf("seen context = %+v", seen[0])
	}
	if updated == nil || updated.Status != GoalStatusActive || updated.Spent.Runs != 1 || updated.Spent.Tokens != 50 || updated.ConsecutiveNoProgress != 0 {
		t.Fatalf("updated = %+v", updated)
	}
	if updated.NextRunAt == nil || *updated.NextRunAt != FormatISO(nowMs+20*60_000) {
		t.Fatalf("nextRunAt = %v", updated.NextRunAt)
	}
	reports := store.ListReports(goal.ID)
	if len(reports) != 1 || !reports[0].Progress || strings.Join(reports[0].Evidence, ",") != "npm test passed" {
		t.Fatalf("reports = %+v", reports)
	}
}

func TestAutonomousHostStallsAndPausesAfterTwoRunsWithoutProgress(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store, dir := newHostTestStore(t, &nowMs)
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Stalling work",
		Detail:    "Never reports evidence",
		Workspace: "/repo/a",
	})
	if err != nil {
		t.Fatal(err)
	}
	stalling := func(ctx context.Context, c AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		return AutonomousRunResult{Summary: "Looked around", Evidence: []string{}, Progress: false}, nil
	}
	runOneTick(t, store, &nowMs, dir, stalling)
	afterFirst := store.GetGoal(goal.ID)
	if afterFirst == nil || afterFirst.Status != GoalStatusActive || afterFirst.ConsecutiveNoProgress != 1 {
		t.Fatalf("afterFirst = %+v", afterFirst)
	}
	next, _ := ParseISOMillis(*afterFirst.NextRunAt)
	nowMs = next
	runOneTick(t, store, &nowMs, dir, stalling)
	afterSecond := store.GetGoal(goal.ID)
	if afterSecond == nil || afterSecond.Status != GoalStatusPaused || afterSecond.ConsecutiveNoProgress != 2 {
		t.Fatalf("afterSecond = %+v", afterSecond)
	}
	if len(afterSecond.Blockers) == 0 || !strings.Contains(afterSecond.Blockers[0], "without verified progress") {
		t.Fatalf("blockers = %v", afterSecond.Blockers)
	}
	if afterSecond.NextRunAt != nil {
		t.Fatal("nextRunAt should be cleared")
	}
}

func TestAutonomousHostPausesGoalOnceBudgetExhausted(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store, dir := newHostTestStore(t, &nowMs)
	runBudgeted, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "One run only",
		Detail:    "Budget is one heartbeat",
		Workspace: "/repo/a",
		Budget:    &AutonomousGoalBudget{MaxRuns: f64Ptr(1)},
	})
	if err != nil {
		t.Fatal(err)
	}
	tokenBudgeted, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Token cap",
		Detail:    "Stops when tokens run out",
		Workspace: "/repo/b",
		Budget:    &AutonomousGoalBudget{MaxTokens: f64Ptr(100)},
	})
	if err != nil {
		t.Fatal(err)
	}
	host := makeTestHost(store, &nowMs, func(ctx context.Context, c AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		tokens := 10.0
		if c.Goal.Title == "Token cap" {
			tokens = 120
		}
		return AutonomousRunResult{Summary: "Made progress", Evidence: []string{"commit abc123"}, Progress: true, Tokens: f64Ptr(tokens)}, nil
	}, hostOverride{dir: dir})
	if !host.Start() {
		t.Fatal("start failed")
	}
	waitForGoal(t, store, runBudgeted.ID, func(goal *AutonomousGoal) bool {
		return goal.Status == GoalStatusPaused && len(goal.Blockers) > 0
	})
	waitForGoal(t, store, tokenBudgeted.ID, func(goal *AutonomousGoal) bool {
		return goal.Status == GoalStatusPaused && len(goal.Blockers) > 0
	})
	host.Stop()
	runsGoal := store.GetGoal(runBudgeted.ID)
	if runsGoal == nil || runsGoal.Status != GoalStatusPaused || len(runsGoal.Blockers) == 0 || runsGoal.Blockers[0] != "run budget exhausted" {
		t.Fatalf("runsGoal = %+v", runsGoal)
	}
	tokensGoal := store.GetGoal(tokenBudgeted.ID)
	if tokensGoal == nil || tokensGoal.Status != GoalStatusPaused || len(tokensGoal.Blockers) == 0 || tokensGoal.Blockers[0] != "token budget exhausted" {
		t.Fatalf("tokensGoal = %+v", tokensGoal)
	}
}

func TestAutonomousHostBacksOffOnFailuresAndPausesAfterThree(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store, dir := newHostTestStore(t, &nowMs)
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Flaky work",
		Detail:    "Executor keeps throwing",
		Workspace: "/repo/a",
	})
	if err != nil {
		t.Fatal(err)
	}
	failing := func(ctx context.Context, c AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		return AutonomousRunResult{}, errTestFailed
	}
	runOneTick(t, store, &nowMs, dir, failing)
	current := waitForGoal(t, store, goal.ID, func(goal *AutonomousGoal) bool { return goal.ConsecutiveFailures >= 1 })
	if current == nil || current.Status != GoalStatusActive || current.ConsecutiveFailures != 1 {
		t.Fatalf("current = %+v", current)
	}
	if current.NextRunAt == nil || *current.NextRunAt != FormatISO(nowMs+40*60_000) {
		t.Fatalf("nextRunAt = %v", current.NextRunAt)
	}
	next, _ := ParseISOMillis(*current.NextRunAt)
	nowMs = next
	runOneTick(t, store, &nowMs, dir, failing)
	current = waitForGoal(t, store, goal.ID, func(goal *AutonomousGoal) bool { return goal.ConsecutiveFailures >= 2 })
	if current == nil || current.ConsecutiveFailures != 2 {
		t.Fatalf("current = %+v", current)
	}
	if current.NextRunAt == nil || *current.NextRunAt != FormatISO(nowMs+80*60_000) {
		t.Fatalf("nextRunAt = %v", current.NextRunAt)
	}
	next, _ = ParseISOMillis(*current.NextRunAt)
	nowMs = next
	runOneTick(t, store, &nowMs, dir, failing)
	current = waitForGoal(t, store, goal.ID, func(goal *AutonomousGoal) bool { return goal.Status == GoalStatusPaused })
	if current == nil || current.Status != GoalStatusPaused || current.ConsecutiveFailures != 3 {
		t.Fatalf("current = %+v", current)
	}
	if len(current.Blockers) == 0 || !strings.Contains(current.Blockers[0], "3 consecutive failures") {
		t.Fatalf("blockers = %v", current.Blockers)
	}
}

var errTestFailed = testError("executor failed")

type testError string

func (e testError) Error() string { return string(e) }

func TestAutonomousHostRestsAtLeastAnHourAfterRateLimitFailure(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store, dir := newHostTestStore(t, &nowMs)
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Rate limited",
		Detail:    "Provider returns 429",
		Workspace: "/repo/a",
	})
	if err != nil {
		t.Fatal(err)
	}
	runOneTick(t, store, &nowMs, dir, func(ctx context.Context, c AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		return AutonomousRunResult{}, testError("429 rate limit exceeded")
	})
	updated := store.GetGoal(goal.ID)
	if updated == nil || updated.NextRunAt == nil || *updated.NextRunAt != FormatISO(nowMs+60*60_000) {
		t.Fatalf("updated = %+v", updated)
	}
}

func TestAutonomousHostLetsOnlyOneLeaderRunGoalsAndFollowersSkipTicks(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store, dir := newHostTestStore(t, &nowMs)
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Single leader",
		Detail:    "Only the leader may claim",
		Workspace: "/repo/a",
	})
	if err != nil {
		t.Fatal(err)
	}
	leaderRuns := int64(0)
	followerRuns := int64(0)
	leader := makeTestHost(store, &nowMs, func(ctx context.Context, c AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		leaderRuns++
		return AutonomousRunResult{Summary: "leader ran", Evidence: []string{"ok"}, Progress: true}, nil
	}, hostOverride{owner: "leader", dir: dir})
	follower := makeTestHost(store, &nowMs, func(ctx context.Context, c AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		followerRuns++
		return AutonomousRunResult{Summary: "follower ran", Progress: false}, nil
	}, hostOverride{owner: "follower", dir: dir})
	if !leader.Start() {
		t.Fatal("leader start failed")
	}
	time.Sleep(80 * time.Millisecond)
	if _, err := leader.Tick(); err != nil {
		t.Fatal(err)
	}
	followerTick, err := follower.Tick()
	if err != nil {
		t.Fatal(err)
	}
	leader.Stop()
	if followerTick.Skipped == nil || *followerTick.Skipped != "not-leader" {
		t.Fatalf("follower skipped = %v", followerTick.Skipped)
	}
	if leaderRuns != 1 {
		t.Fatalf("leaderRuns = %d", leaderRuns)
	}
	if followerRuns != 0 {
		t.Fatalf("followerRuns = %d", followerRuns)
	}
	if got := store.GetGoal(goal.ID); got == nil || got.Spent.Runs != 1 {
		t.Fatalf("goal = %+v", got)
	}
}

func TestAutonomousHostDoesNotClaimGoalsWhileBatteryPolicyPausesWork(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store, dir := newHostTestStore(t, &nowMs)
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Battery guarded",
		Detail:    "Paused at critical battery",
		Workspace: "/repo/a",
	})
	if err != nil {
		t.Fatal(err)
	}
	paused := true
	pausedNotices := 0
	host := makeTestHost(store, &nowMs, func(ctx context.Context, c AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		return AutonomousRunResult{Summary: "ran", Evidence: []string{"ok"}, Progress: true}, nil
	}, hostOverride{
		dir: dir,
		getPower: func() (AutonomousHostPowerPolicy, error) {
			return AutonomousHostPowerPolicy{PauseAutonomousGoals: paused}, nil
		},
		onPower: func(policy AutonomousHostPowerPolicy) {
			pausedNotices++
		},
	})
	host.Start()
	time.Sleep(80 * time.Millisecond)
	first, err := host.Tick()
	if err != nil {
		t.Fatal(err)
	}
	second, err := host.Tick()
	if err != nil {
		t.Fatal(err)
	}
	if !first.PausedByPower || first.Skipped == nil || *first.Skipped != "paused-by-power" {
		t.Fatalf("first = %+v", first)
	}
	if !second.PausedByPower {
		t.Fatalf("second = %+v", second)
	}
	if pausedNotices != 1 {
		t.Fatalf("pausedNotices = %d", pausedNotices)
	}
	untouched := store.GetGoal(goal.ID)
	if untouched == nil || untouched.Status != GoalStatusActive || untouched.Spent.Runs != 0 {
		t.Fatalf("untouched = %+v", untouched)
	}
	if len(store.ListReports(goal.ID)) != 0 {
		t.Fatal("expected no reports while paused by power")
	}
	paused = false
	resumed, err := host.Tick()
	if err != nil {
		t.Fatal(err)
	}
	host.Stop()
	if resumed.PausedByPower {
		t.Fatalf("resumed = %+v", resumed)
	}
	if got := store.GetGoal(goal.ID); got == nil || got.Spent.Runs != 1 {
		t.Fatalf("goal = %+v", got)
	}
}
