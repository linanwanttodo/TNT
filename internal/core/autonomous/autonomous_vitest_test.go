// 自主目标存储与调度的翻译测试（对应 TS core/autonomous/autonomous.vitest.ts）。
//
// 来源：core/autonomous/autonomous.vitest.ts
package autonomous

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

func strPtr(v string) *string   { return &v }
func f64Ptr(v float64) *float64 { return &v }

func regexpMatch(pattern, text string) bool {
	matched, err := regexp.MatchString(pattern, text)
	return err == nil && matched
}

func newTestStore(t *testing.T, nowMs *int64, intervalMinutes float64) *AutonomousGoalStore {
	t.Helper()
	store, err := NewAutonomousGoalStore(AutonomousGoalStoreOptions{
		Dir:             t.TempDir(),
		Now:             func() int64 { return *nowMs },
		IntervalMinutes: f64Ptr(intervalMinutes),
	})
	if err != nil {
		t.Fatalf("NewAutonomousGoalStore: %v", err)
	}
	return store
}

func TestAutonomousStorePersistsUserGoalAndKeepsOneActivePerWorkspace(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	dir := t.TempDir()
	store, err := NewAutonomousGoalStore(AutonomousGoalStoreOptions{
		Dir:             dir,
		Now:             func() int64 { return nowMs },
		IntervalMinutes: f64Ptr(30),
	})
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Improve TNT",
		Detail:    "Make the CLI faster without breaking tests",
		Workspace: "/repo/a",
		Budget:    &AutonomousGoalBudget{MaxRuns: f64Ptr(4), MaxTokens: f64Ptr(1000)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != GoalStatusActive {
		t.Fatalf("first status = %s", first.Status)
	}
	if first.RequiresConfirmation {
		t.Fatal("first requiresConfirmation should be false")
	}
	second, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Second goal",
		Detail:    "Runs after the first finishes",
		Workspace: "/repo/a",
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.Status != GoalStatusQueued {
		t.Fatalf("second status = %s", second.Status)
	}
	if second.RequiresConfirmation {
		t.Fatal("second requiresConfirmation should be false")
	}
	otherWorkspace, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Other repo",
		Detail:    "Can run in parallel",
		Workspace: "/repo/b",
	})
	if err != nil {
		t.Fatal(err)
	}
	if otherWorkspace.Status != GoalStatusActive {
		t.Fatalf("otherWorkspace status = %s", otherWorkspace.Status)
	}

	reloadedStore, err := NewAutonomousGoalStore(AutonomousGoalStoreOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	reloaded := reloadedStore.ListGoals()
	gotIDs := make([]string, 0, len(reloaded))
	for _, goal := range reloaded {
		gotIDs = append(gotIDs, goal.ID)
	}
	wantIDs := []string{first.ID, second.ID, otherWorkspace.ID}
	sort.Strings(gotIDs)
	sort.Strings(wantIDs)
	if strings.Join(gotIDs, ",") != strings.Join(wantIDs, ",") {
		t.Fatalf("reloaded ids = %v want %v", gotIDs, wantIDs)
	}
	if len(store.PendingConfirmations()) != 0 {
		t.Fatal("pendingConfirmations should be empty")
	}
}

func TestAutonomousStoreQueuesAgentProposalsAndApprovesWithinDirection(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store := newTestStore(t, &nowMs, 30)
	source := GoalSourceAgentProposed
	outside, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Proposal",
		Detail:    "Something new",
		Source:    &source,
		Workspace: "/repo/a",
	})
	if err != nil {
		t.Fatal(err)
	}
	if outside.Status != GoalStatusQueued || !outside.RequiresConfirmation {
		t.Fatalf("outside = %+v", outside)
	}
	pending := store.PendingConfirmations()
	if len(pending) != 1 || pending[0].ID != outside.ID {
		t.Fatalf("pending = %+v", pending)
	}
	approved, err := store.ApproveGoal(outside.ID)
	if err != nil {
		t.Fatal(err)
	}
	if approved.Status != GoalStatusActive {
		t.Fatalf("approved status = %s", approved.Status)
	}

	direction, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Direction",
		Detail:    "Optimize TNT",
		Workspace: "/repo/dir",
	})
	if err != nil {
		t.Fatal(err)
	}
	subgoal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Subgoal",
		Detail:    "Speed up startup",
		Source:    &source,
		ParentID:  strPtr(direction.ID),
		Workspace: "/repo/dir/sub",
	})
	if err != nil {
		t.Fatal(err)
	}
	if subgoal.RequiresConfirmation {
		t.Fatal("subgoal should not require confirmation")
	}
	if subgoal.Status != GoalStatusActive {
		t.Fatalf("subgoal status = %s", subgoal.Status)
	}
	sameWorkspaceSubgoal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Same workspace subgoal",
		Detail:    "Refactor core",
		Source:    &source,
		ParentID:  strPtr(direction.ID),
		Workspace: "/repo/dir",
	})
	if err != nil {
		t.Fatal(err)
	}
	if sameWorkspaceSubgoal.RequiresConfirmation {
		t.Fatal("sameWorkspaceSubgoal should not require confirmation")
	}
	if sameWorkspaceSubgoal.Status != GoalStatusQueued {
		t.Fatalf("sameWorkspaceSubgoal status = %s", sameWorkspaceSubgoal.Status)
	}
	if _, err := store.ApproveGoal(sameWorkspaceSubgoal.ID); err == nil {
		t.Fatal("expected approveGoal to fail")
	} else {
		var goalErr *AutonomousGoalError
		if !errors.As(err, &goalErr) {
			t.Fatalf("expected AutonomousGoalError, got %T", err)
		}
	}
	if _, err := store.PauseGoal(direction.ID); err != nil {
		t.Fatal(err)
	}
	promoted, err := store.PromoteQueued()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, goal := range promoted {
		if goal.ID == sameWorkspaceSubgoal.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("expected sameWorkspaceSubgoal to be promoted")
	}
}

func TestAutonomousStoreEnforcesDueTimeBudgetAndRunningState(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store := newTestStore(t, &nowMs, 30)
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Budgeted goal",
		Detail:    "Check the build",
		Workspace: "/repo/a",
		Budget:    &AutonomousGoalBudget{MaxRuns: f64Ptr(1), MaxTokens: f64Ptr(100), MaxCostUsd: f64Ptr(1)},
	})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := store.ClaimRun(goal.ID, ClaimRunOptions{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if claimed.Spent.Runs != 1 {
		t.Fatalf("runs = %d", claimed.Spent.Runs)
	}
	if claimed.RunningSince == nil || *claimed.RunningSince != FormatISO(nowMs) {
		t.Fatalf("runningSince = %v", claimed.RunningSince)
	}
	if _, err := store.ClaimRun(goal.ID, ClaimRunOptions{Force: true}); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("expected already running error, got %v", err)
	}

	nowMs += 60_000
	settled, err := store.RecordReport(goal.ID, RecordReportInput{
		Summary:  "tests pass",
		Evidence: []string{"vitest run: 12 passed"},
		Progress: true,
		Tokens:   f64Ptr(40),
		CostUsd:  f64Ptr(0.25),
	})
	if err != nil {
		t.Fatal(err)
	}
	if settled.Spent.Tokens != 40 {
		t.Fatalf("tokens = %v", settled.Spent.Tokens)
	}
	if settled.Status != GoalStatusPaused {
		t.Fatalf("status = %s", settled.Status)
	}
	if !strings.Contains(strings.Join(settled.Blockers, " "), "run budget") {
		t.Fatalf("blockers = %v", settled.Blockers)
	}
	if reason := BudgetExhaustionReason(settled, nowMs); reason != "run budget exhausted" {
		t.Fatalf("reason = %s", reason)
	}
	if _, err := store.ClaimRun(goal.ID); err == nil || !strings.Contains(err.Error(), "not active") {
		t.Fatalf("expected not active, got %v", err)
	}
	if summary := RemainingBudgetSummary(settled, nowMs); !strings.Contains(summary, "tokens 60/100") {
		t.Fatalf("summary = %s", summary)
	}
}

func TestAutonomousStorePausesAfterTwoRunsWithoutProgress(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store := newTestStore(t, &nowMs, 30)
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Stuck goal",
		Detail:    "Try to move forward",
		Workspace: "/repo/stuck",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClaimRun(goal.ID, ClaimRunOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	updated, err := store.RecordReport(goal.ID, RecordReportInput{
		Summary:  "looked around",
		Evidence: []string{},
		Progress: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != GoalStatusActive || updated.ConsecutiveNoProgress != 1 {
		t.Fatalf("after first = %+v", updated)
	}
	if _, err := store.ClaimRun(goal.ID, ClaimRunOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	updated, err = store.RecordReport(goal.ID, RecordReportInput{
		Summary:  "still nothing",
		Evidence: []string{"git status: clean"},
		Progress: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != GoalStatusPaused {
		t.Fatalf("status = %s", updated.Status)
	}
	if len(updated.Blockers) == 0 || !strings.Contains(updated.Blockers[0], "without verified progress") {
		t.Fatalf("blockers = %v", updated.Blockers)
	}
	reports := store.ListReports(goal.ID)
	if len(reports) != 2 {
		t.Fatalf("reports = %d", len(reports))
	}
	if strings.Join(reports[1].Evidence, ",") != "git status: clean" {
		t.Fatalf("evidence = %v", reports[1].Evidence)
	}
	if len(store.DueGoals(nowMs+10*60_000)) != 0 {
		t.Fatal("expected no due goals")
	}
}

func TestAutonomousStoreBacksOffFailuresPausesAfterThreeAndEnforcesRateLimit(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store := newTestStore(t, &nowMs, 30)
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Flaky goal",
		Detail:    "May be rate limited",
		Workspace: "/repo/rate",
	})
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.RecordFailure(goal.ID, RecordFailureOptions{Error: "rate limited", RateLimited: true})
	if err != nil {
		t.Fatal(err)
	}
	firstNext, _ := ParseISOMillis(*first.NextRunAt)
	if firstNext-nowMs < 60*60_000 {
		t.Fatalf("first backoff = %d", firstNext-nowMs)
	}
	if first.Status != GoalStatusActive {
		t.Fatalf("first status = %s", first.Status)
	}
	nowMs += 2 * 60 * 60_000
	second, err := store.RecordFailure(goal.ID, RecordFailureOptions{Error: "timeout"})
	if err != nil {
		t.Fatal(err)
	}
	secondNext, _ := ParseISOMillis(*second.NextRunAt)
	if secondNext-nowMs != 2*60*60_000 {
		t.Fatalf("second backoff = %d", secondNext-nowMs)
	}
	nowMs += 3 * 60 * 60_000
	third, err := store.RecordFailure(goal.ID, RecordFailureOptions{Error: "boom"})
	if err != nil {
		t.Fatal(err)
	}
	if third.Status != GoalStatusPaused {
		t.Fatalf("third status = %s", third.Status)
	}
	if len(third.Blockers) == 0 || !strings.Contains(third.Blockers[0], "3 consecutive failures") {
		t.Fatalf("blockers = %v", third.Blockers)
	}
	if len(store.ListReports(goal.ID)) != 3 {
		t.Fatalf("reports = %d", len(store.ListReports(goal.ID)))
	}
}

func TestAutonomousStorePauseResumeRedirectStopAllAndRecovery(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store := newTestStore(t, &nowMs, 30)
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Recoverable",
		Detail:    "Survives restart",
		Workspace: "/repo/recover",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClaimRun(goal.ID, ClaimRunOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	recovered, err := store.RecoverInterrupted(nowMs + 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(recovered) != 1 {
		t.Fatalf("recovered = %d", len(recovered))
	}
	if recovered[0].RunningSince != nil {
		t.Fatal("runningSince should be cleared")
	}
	reports := store.ListReports(goal.ID)
	if len(reports) == 0 || reports[len(reports)-1].Interrupted == nil || !*reports[len(reports)-1].Interrupted {
		t.Fatal("last report should be interrupted")
	}

	if _, err := store.RedirectGoal(goal.ID, RedirectAutonomousGoalInput{
		Title:     strPtr("Redirected"),
		Detail:    strPtr("Focus on tests"),
		NextRunAt: strPtr(FormatISO(nowMs + 5000)),
	}); err != nil {
		t.Fatal(err)
	}
	if got := store.GetGoal(goal.ID); got == nil || got.Title != "Redirected" {
		t.Fatalf("goal = %+v", got)
	}
	if len(store.DueGoals(nowMs+4000)) != 0 {
		t.Fatal("should not be due at +4s")
	}
	if len(store.DueGoals(nowMs+5000)) != 1 {
		t.Fatal("should be due at +5s")
	}
	paused, err := store.PauseGoal(goal.ID)
	if err != nil {
		t.Fatal(err)
	}
	if paused.Status != GoalStatusPaused {
		t.Fatalf("paused = %s", paused.Status)
	}
	resumed, err := store.ResumeGoal(goal.ID)
	if err != nil {
		t.Fatal(err)
	}
	if resumed.Status != GoalStatusActive {
		t.Fatalf("resumed = %s", resumed.Status)
	}
	stopped, err := store.StopAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(stopped) != 1 || stopped[0].ID != goal.ID {
		t.Fatalf("stopped = %+v", stopped)
	}
	if got := store.GetGoal(goal.ID); got == nil || got.Status != GoalStatusPaused {
		t.Fatalf("goal after stopAll = %+v", got)
	}
	if err := store.DropGoal(goal.ID); err != nil {
		t.Fatal(err)
	}
	if store.GetGoal(goal.ID) != nil {
		t.Fatal("goal should be dropped")
	}
}

func TestAutonomousStoreCapsStoredReportsAndWritesPrivateFiles(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	dir := t.TempDir()
	store, err := NewAutonomousGoalStore(AutonomousGoalStoreOptions{
		Dir:             dir,
		Now:             func() int64 { return nowMs },
		IntervalMinutes: f64Ptr(30),
	})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Chatty goal",
		Detail:    "Many reports",
		Workspace: "/repo/chatty",
	})
	if err != nil {
		t.Fatal(err)
	}
	for index := 0; index < MAX_STORED_REPORTS+5; index++ {
		nowMs += 1000
		if _, err := store.RecordReport(goal.ID, RecordReportInput{
			Summary:  "report " + itoa(index),
			Evidence: []string{},
			Progress: true,
		}); err != nil {
			t.Fatal(err)
		}
		if current := store.GetGoal(goal.ID); current != nil && current.Status == GoalStatusPaused {
			if _, err := store.ResumeGoal(goal.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	reports := store.ListReports(goal.ID)
	if len(reports) != MAX_STORED_REPORTS {
		t.Fatalf("reports = %d", len(reports))
	}
	if reports[0].Summary != "report 5" {
		t.Fatalf("first summary = %s", reports[0].Summary)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, "goals.json"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %o", info.Mode().Perm())
		}
	}
}

func TestComputeNextRunAtBoundedExponentialDelays(t *testing.T) {
	base := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC).UnixMilli()
	delayOf := func(options NextRunOptions) int64 {
		next, _ := ParseISOMillis(ComputeNextRunAt(options))
		return next - base
	}
	if got := delayOf(NextRunOptions{NowMs: base, IntervalMinutes: f64Ptr(30)}); got != 30*60_000 {
		t.Fatalf("base delay = %d", got)
	}
	if got := delayOf(NextRunOptions{NowMs: base, IntervalMinutes: f64Ptr(30), ConsecutiveFailures: 2}); got != 120*60_000 {
		t.Fatalf("2 failures delay = %d", got)
	}
	if got := delayOf(NextRunOptions{NowMs: base, IntervalMinutes: f64Ptr(30), ConsecutiveFailures: 50}); got != 24*60*60_000 {
		t.Fatalf("50 failures delay = %d", got)
	}
	if got := delayOf(NextRunOptions{NowMs: base, IntervalMinutes: f64Ptr(5), RateLimited: true}); got != 60*60_000 {
		t.Fatalf("rate limited delay = %d", got)
	}
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}
