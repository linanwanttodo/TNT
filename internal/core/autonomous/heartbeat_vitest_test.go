// 心跳运行器与唤醒提示词的翻译测试（对应 TS core/autonomous/heartbeat.vitest.ts）。
//
// 来源：core/autonomous/heartbeat.vitest.ts
package autonomous

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type status429Error struct{ message string }

func (e *status429Error) Error() string   { return e.message }
func (e *status429Error) StatusCode() int { return 429 }

func intPtr(v int) *int       { return &v }
func int64Ptr(v int64) *int64 { return &v }

func makeRunner(store *AutonomousGoalStore, nowMs *int64, runGoal func(context.Context, AutonomousHeartbeatContext) (AutonomousRunResult, error), intervalMs ...int64) *AutonomousHeartbeatRunner {
	options := AutonomousHeartbeatRunnerOptions{
		Store:    store,
		RunGoal:  runGoal,
		Now:      func() int64 { return *nowMs },
		TimeZone: "UTC",
	}
	if len(intervalMs) > 0 {
		options.IntervalMs = int64Ptr(intervalMs[0])
	}
	return NewAutonomousHeartbeatRunner(options)
}

func TestBuildAutonomousWakePromptIncludesTimeGoalBudgetReportsAndSafety(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store := newTestStore(t, &nowMs, 20)
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Stabilize build",
		Detail:    "Fix flaky core tests without widening scope",
		Workspace: "/repo/build",
		Budget:    &AutonomousGoalBudget{MaxTokens: f64Ptr(1000), MaxRuns: f64Ptr(5)},
	})
	if err != nil {
		t.Fatal(err)
	}
	nowMs += 1000
	reports := make([]AutonomousReport, 0, 6)
	for index := 0; index < 6; index++ {
		report := AutonomousReport{
			GoalID:   goal.ID,
			At:       FormatISO(nowMs + int64(index)*1000),
			Summary:  "report " + itoa(index),
			Evidence: []string{"evidence " + itoa(index)},
			Progress: index%2 == 0,
			NextStep: strPtr("next " + itoa(index)),
		}
		if index == 5 {
			report.Blockers = []string{"needs user approval"}
		}
		reports = append(reports, report)
	}
	goalCopy := *goal
	goalCopy.Spent = AutonomousGoalSpent{Tokens: 100, CostUsd: 0.25, Runs: 2}
	runNumber := 2
	context := BuildAutonomousWakeContext(AutonomousWakeContextInput{
		Goal:           &goalCopy,
		RunNumber:      &runNumber,
		RecentReports:  reports,
		NowMs:          time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli(),
		TimeZone:       "UTC",
		ExistingPrompt: "Existing turn prefix\nmust stay first.",
	})

	if context.RunNumber != 2 || context.Attempt != 2 {
		t.Fatalf("runNumber/attempt = %d/%d", context.RunNumber, context.Attempt)
	}
	if context.BudgetSummary != "tokens 900/1000, runs 3/5" {
		t.Fatalf("budgetSummary = %q", context.BudgetSummary)
	}
	if len(context.RecentReports) != 5 {
		t.Fatalf("recentReports = %d", len(context.RecentReports))
	}
	if context.RecentReports[0].Summary != "report 1" {
		t.Fatalf("first recent = %s", context.RecentReports[0].Summary)
	}
	for _, report := range context.RecentReports {
		if report.Summary == "report 0" {
			t.Fatal("report 0 should be excluded")
		}
	}

	prompt := context.WakePrompt
	checks := []string{
		"Current local time: 2026-12-20 10:00 (UTC)",
		"Stabilize build",
		"Fix flaky core tests without widening scope",
		"/repo/build",
		"tokens 900/1000",
		"Spent: tokens 100, cost $0.2500, runs 2",
		"evidence 5",
		"Next step: next 5",
		"Blockers: needs user approval",
	}
	if !strings.HasPrefix(prompt, "Existing turn prefix\nmust stay first.") {
		t.Fatal("existing prompt prefix was not preserved")
	}
	for _, want := range checks {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q", want)
		}
	}
	if strings.Contains(prompt, "evidence 0") {
		t.Fatal("prompt should not contain evidence 0")
	}
	regexChecks := []string{
		`(?i)verify evidence.*before claiming progress`,
		`(?i)do not bypass permissions`,
		`(?i)requiring user input must stay blocked or queued`,
		`(?i)do not push to main unless the goal explicitly`,
		`(?i)output bounded`,
	}
	for _, pattern := range regexChecks {
		if !regexpMatch(pattern, prompt) {
			t.Fatalf("prompt missing pattern %q", pattern)
		}
	}
	if context.Signal.Err() != nil {
		t.Fatal("signal should not be aborted")
	}

	// 上下文持有快照，而不是存储里的活引用。
	context.Goal.Title = "mutated"
	if goal.Title != "Stabilize build" {
		t.Fatal("mutating context goal must not mutate store goal")
	}
}

func TestBuildAutonomousWakePromptDirectlyWithoutExistingPrefix(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store := newTestStore(t, &nowMs, 20)
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Standalone",
		Detail:    "No prior prompt",
		Workspace: "/repo/solo",
	})
	if err != nil {
		t.Fatal(err)
	}
	prompt := BuildAutonomousWakePrompt(AutonomousWakeContextInput{
		Goal:     goal,
		NowMs:    time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli(),
		TimeZone: "UTC",
	})
	if !strings.Contains(prompt, "run 1") {
		t.Fatal("prompt missing run 1")
	}
	if !strings.Contains(prompt, "No previous reports") {
		t.Fatal("prompt missing no previous reports")
	}
	if !regexpMatch(`Remaining: unbounded`, prompt) {
		t.Fatal("prompt missing unbounded remaining")
	}
	if !regexpMatch(`Do not push to main`, prompt) {
		t.Fatal("prompt missing push safety rule")
	}
}

func TestHeartbeatRunnerWakesDueGoalAndPersistsReport(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store := newTestStore(t, &nowMs, 20)
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Improve startup",
		Detail:    "Measure and reduce startup time",
		Workspace: "/repo/startup",
		Budget:    &AutonomousGoalBudget{MaxTokens: f64Ptr(1000), MaxCostUsd: f64Ptr(1), MaxRuns: f64Ptr(5)},
	})
	if err != nil {
		t.Fatal(err)
	}
	goalsToRun := int64(0)
	var seenContext *AutonomousHeartbeatContext
	signalAbortedDuringRun := true
	runGoal := func(ctx context.Context, context AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		atomic.AddInt64(&goalsToRun, 1)
		signalAbortedDuringRun = context.Signal.Err() != nil
		seenContext = &context
		return AutonomousRunResult{
			Summary:  "profiled startup and removed eager import",
			Evidence: []string{"vitest core: 12 passed", "git show --stat: abc123"},
			Progress: true,
			Tokens:   f64Ptr(120),
			CostUsd:  f64Ptr(0.5),
			NextStep: strPtr("split another module"),
		}, nil
	}
	runner := makeRunner(store, &nowMs, runGoal)
	result, err := runner.RunOnce()
	if err != nil {
		t.Fatal(err)
	}
	if result.Skipped != nil {
		t.Fatalf("skipped = %s", *result.Skipped)
	}
	if len(result.Outcomes) != 1 {
		t.Fatalf("outcomes = %d", len(result.Outcomes))
	}
	outcome := result.Outcomes[0]
	if outcome.GoalID != goal.ID || outcome.Outcome != OutcomeReported || !outcome.ReportRecorded || outcome.Status == nil || *outcome.Status != GoalStatusActive {
		t.Fatalf("outcome = %+v", outcome)
	}
	if atomic.LoadInt64(&goalsToRun) != 1 {
		t.Fatal("runGoal should be called once")
	}
	if seenContext.RunNumber != 1 {
		t.Fatalf("runNumber = %d", seenContext.RunNumber)
	}
	if seenContext.BudgetSummary != "tokens 1000/1000, cost $1.0000/$1.0000, runs 4/5" {
		t.Fatalf("budgetSummary = %q", seenContext.BudgetSummary)
	}
	if !strings.Contains(seenContext.WakePrompt, "Current local time:") || !strings.Contains(seenContext.WakePrompt, "Improve startup") {
		t.Fatal("wake prompt missing fields")
	}
	if len(seenContext.RecentReports) != 0 {
		t.Fatal("expected no recent reports")
	}
	if signalAbortedDuringRun {
		t.Fatal("signal should not be aborted")
	}

	updated := store.GetGoal(goal.ID)
	if updated == nil || updated.Spent.Tokens != 120 || updated.Spent.CostUsd != 0.5 || updated.Spent.Runs != 1 {
		t.Fatalf("updated = %+v", updated)
	}
	if updated.NextRunAt == nil || *updated.NextRunAt != FormatISO(nowMs+20*60_000) {
		t.Fatalf("nextRunAt = %v", updated.NextRunAt)
	}
	reports := store.ListReports(goal.ID)
	if len(reports) != 1 {
		t.Fatalf("reports = %d", len(reports))
	}
	report := reports[0]
	if report.Summary != "profiled startup and removed eager import" || !report.Progress {
		t.Fatalf("report = %+v", report)
	}
	if report.NextStep == nil || *report.NextStep != "split another module" {
		t.Fatalf("nextStep = %v", report.NextStep)
	}
	if report.Spent == nil || report.Spent.Tokens == nil || *report.Spent.Tokens != 120 || report.Spent.CostUsd == nil || *report.Spent.CostUsd != 0.5 {
		t.Fatalf("spent = %+v", report.Spent)
	}
}

func TestHeartbeatRunnerSkipsGoalsNotDueYet(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store := newTestStore(t, &nowMs, 20)
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Later",
		Detail:    "Scheduled in the future",
		Workspace: "/repo/later",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RedirectGoal(goal.ID, RedirectAutonomousGoalInput{NextRunAt: strPtr(FormatISO(nowMs + 10*60_000))}); err != nil {
		t.Fatal(err)
	}
	called := int64(0)
	runner := makeRunner(store, &nowMs, func(ctx context.Context, c AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		atomic.AddInt64(&called, 1)
		return AutonomousRunResult{Summary: "should not run", Progress: true}, nil
	})
	result, err := runner.RunOnce()
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Outcomes) != 0 {
		t.Fatalf("outcomes = %d", len(result.Outcomes))
	}
	if atomic.LoadInt64(&called) != 0 {
		t.Fatal("runGoal should not be called")
	}
}

func TestHeartbeatRunnerHandlesBudgetExhaustionAndPausesGoal(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store := newTestStore(t, &nowMs, 20)
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Exhausted",
		Detail:    "No runs left",
		Workspace: "/repo/exhausted",
		Budget:    &AutonomousGoalBudget{MaxRuns: f64Ptr(0)},
	})
	if err != nil {
		t.Fatal(err)
	}
	called := int64(0)
	runner := makeRunner(store, &nowMs, func(ctx context.Context, c AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		atomic.AddInt64(&called, 1)
		return AutonomousRunResult{Summary: "never called", Progress: true}, nil
	})
	result, err := runner.RunOnce()
	if err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt64(&called) != 0 {
		t.Fatal("runGoal should not be called")
	}
	if len(result.Outcomes) != 1 {
		t.Fatalf("outcomes = %d", len(result.Outcomes))
	}
	outcome := result.Outcomes[0]
	if outcome.GoalID != goal.ID || outcome.Outcome != OutcomeSkipped || !outcome.ReportRecorded || outcome.Status == nil || *outcome.Status != GoalStatusPaused {
		t.Fatalf("outcome = %+v", outcome)
	}
	if outcome.Reason == nil || !regexpMatch(`budgetExhausted: run budget`, *outcome.Reason) {
		t.Fatalf("reason = %v", outcome.Reason)
	}
	updated := store.GetGoal(goal.ID)
	if updated == nil || updated.Status != GoalStatusPaused {
		t.Fatalf("updated = %+v", updated)
	}
	if !strings.Contains(strings.Join(updated.Blockers, " "), "run budget exhausted") {
		t.Fatalf("blockers = %v", updated.Blockers)
	}
	reports := store.ListReports(goal.ID)
	if len(reports) != 1 {
		t.Fatalf("reports = %d", len(reports))
	}
	if !regexpMatch(`heartbeat skipped`, reports[0].Summary) {
		t.Fatalf("summary = %s", reports[0].Summary)
	}
	if !strings.Contains(strings.Join(reports[0].Blockers, " "), "run budget exhausted") {
		t.Fatalf("report blockers = %v", reports[0].Blockers)
	}
	second, err := runner.RunOnce()
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Outcomes) != 0 {
		t.Fatalf("second outcomes = %d", len(second.Outcomes))
	}
}

func TestHeartbeatRunnerRecordsThrownErrorsAsFailuresWithBackoffAndRateLimitRest(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store := newTestStore(t, &nowMs, 20)
	failing, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Failing",
		Detail:    "Provider error",
		Workspace: "/repo/failing",
	})
	if err != nil {
		t.Fatal(err)
	}
	limited, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Limited",
		Detail:    "Provider rate limit",
		Workspace: "/repo/limited",
	})
	if err != nil {
		t.Fatal(err)
	}
	runGoal := func(ctx context.Context, context AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		if context.Goal.ID == failing.ID {
			return AutonomousRunResult{}, errors.New("boom")
		}
		return AutonomousRunResult{}, &status429Error{message: "too many requests"}
	}
	runner := makeRunner(store, &nowMs, runGoal)
	result, err := runner.RunOnce()
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Outcomes) != 2 {
		t.Fatalf("outcomes = %d", len(result.Outcomes))
	}
	var failingOutcome, limitedOutcome *AutonomousHeartbeatGoalOutcome
	for i := range result.Outcomes {
		if result.Outcomes[i].GoalID == failing.ID {
			failingOutcome = &result.Outcomes[i]
		}
		if result.Outcomes[i].GoalID == limited.ID {
			limitedOutcome = &result.Outcomes[i]
		}
	}
	if failingOutcome == nil || limitedOutcome == nil {
		t.Fatal("missing outcomes")
	}
	if failingOutcome.Outcome != OutcomeFailed || failingOutcome.Error == nil || *failingOutcome.Error != "boom" || !failingOutcome.ReportRecorded || failingOutcome.RateLimited != nil {
		t.Fatalf("failing outcome = %+v", failingOutcome)
	}
	next, _ := ParseISOMillis(*failingOutcome.NextRunAt)
	if next != nowMs+40*60_000 {
		t.Fatalf("failing nextRunAt = %d", next)
	}
	if limitedOutcome.Outcome != OutcomeFailed || limitedOutcome.RateLimited == nil || !*limitedOutcome.RateLimited {
		t.Fatalf("limited outcome = %+v", limitedOutcome)
	}
	limitedNext, _ := ParseISOMillis(*limitedOutcome.NextRunAt)
	if limitedNext != nowMs+60*60_000 {
		t.Fatalf("limited nextRunAt = %d", limitedNext)
	}
	updated := store.GetGoal(failing.ID)
	if updated == nil || updated.ConsecutiveFailures != 1 || updated.RunningSince != nil {
		t.Fatalf("updated = %+v", updated)
	}
	reports := store.ListReports(failing.ID)
	if len(reports) != 1 || reports[0].Summary != "boom" || len(reports[0].Evidence) != 0 || reports[0].Progress {
		t.Fatalf("reports = %+v", reports)
	}
	again, err := runner.RunOnce(nowMs + 60_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Outcomes) != 0 {
		t.Fatalf("outcomes after 60s = %d", len(again.Outcomes))
	}
}

func TestHeartbeatRunnerKeepsProcessingOtherGoalsWhenOneFails(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store := newTestStore(t, &nowMs, 20)
	first, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Broken goal",
		Detail:    "Throws",
		Workspace: "/repo/broken",
		Priority:  f64Ptr(10),
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Healthy goal",
		Detail:    "Succeeds",
		Workspace: "/repo/healthy",
		Priority:  f64Ptr(1),
	})
	if err != nil {
		t.Fatal(err)
	}
	runGoal := func(ctx context.Context, context AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		if context.Goal.ID == first.ID {
			return AutonomousRunResult{}, errors.New("broken")
		}
		return AutonomousRunResult{Summary: "healthy run", Evidence: []string{"test passed"}, Progress: true}, nil
	}
	runner := makeRunner(store, &nowMs, runGoal)
	result, err := runner.RunOnce()
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Outcomes) != 2 {
		t.Fatalf("outcomes = %d", len(result.Outcomes))
	}
	for _, outcome := range result.Outcomes {
		if outcome.GoalID == first.ID && outcome.Outcome != OutcomeFailed {
			t.Fatalf("first outcome = %+v", outcome)
		}
		if outcome.GoalID == second.ID && outcome.Outcome != OutcomeReported {
			t.Fatalf("second outcome = %+v", outcome)
		}
	}
	reports := store.ListReports(second.ID)
	if len(reports) != 1 || reports[0].Summary != "healthy run" {
		t.Fatalf("reports = %+v", reports)
	}
	if updated := store.GetGoal(second.ID); updated == nil || updated.Spent.Runs != 1 {
		t.Fatalf("updated = %+v", updated)
	}
}

func TestHeartbeatRunnerDoesNotDoubleRunConcurrentTick(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store := newTestStore(t, &nowMs, 20)
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Slow",
		Detail:    "Takes a while",
		Workspace: "/repo/slow",
	})
	if err != nil {
		t.Fatal(err)
	}
	resolveCh := make(chan AutonomousRunResult, 1)
	started := make(chan struct{})
	called := int64(0)
	runGoal := func(ctx context.Context, context AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		atomic.AddInt64(&called, 1)
		close(started)
		return <-resolveCh, nil
	}
	runner := makeRunner(store, &nowMs, runGoal)

	type resultBox struct {
		result AutonomousHeartbeatTickResult
		err    error
	}
	done := make(chan resultBox, 1)
	go func() {
		result, err := runner.RunOnce()
		done <- resultBox{result, err}
	}()
	<-started
	concurrent, err := runner.RunOnce()
	if err != nil {
		t.Fatal(err)
	}
	if concurrent.Skipped == nil || *concurrent.Skipped != "already-running" {
		t.Fatalf("skipped = %v", concurrent.Skipped)
	}
	if len(concurrent.Outcomes) != 0 {
		t.Fatalf("concurrent outcomes = %d", len(concurrent.Outcomes))
	}
	if atomic.LoadInt64(&called) != 1 {
		t.Fatal("runGoal should be called once")
	}
	resolveCh <- AutonomousRunResult{Summary: "finished once", Evidence: []string{"one report"}, Progress: true}
	finished := <-done
	if finished.err != nil {
		t.Fatal(finished.err)
	}
	if len(finished.result.Outcomes) != 1 || finished.result.Outcomes[0].Outcome != OutcomeReported {
		t.Fatalf("finished outcomes = %+v", finished.result.Outcomes)
	}
	if atomic.LoadInt64(&called) != 1 {
		t.Fatal("runGoal should remain called once")
	}
	if reports := store.ListReports(goal.ID); len(reports) != 1 {
		t.Fatalf("reports = %d", len(reports))
	}
}

func TestHeartbeatRunnerSkipsPausedAndStopAllGoals(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store := newTestStore(t, &nowMs, 20)
	paused, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Paused",
		Detail:    "Already paused",
		Workspace: "/repo/paused",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.PauseGoal(paused.ID); err != nil {
		t.Fatal(err)
	}
	stopped, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Stopped",
		Detail:    "Stopped by user",
		Workspace: "/repo/stopped",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.StopAll(); err != nil {
		t.Fatal(err)
	}
	called := int64(0)
	runner := makeRunner(store, &nowMs, func(ctx context.Context, c AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		atomic.AddInt64(&called, 1)
		return AutonomousRunResult{Summary: "should not run", Progress: true}, nil
	})
	result, err := runner.RunOnce()
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Outcomes) != 0 {
		t.Fatalf("outcomes = %d", len(result.Outcomes))
	}
	if atomic.LoadInt64(&called) != 0 {
		t.Fatal("runGoal should not be called")
	}
	if got := store.GetGoal(stopped.ID); got == nil || got.Status != GoalStatusPaused {
		t.Fatalf("stopped goal = %+v", got)
	}
}

func TestHeartbeatRunnerAbortsInFlightRunsOnStopAndRefusesLaterTicks(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store := newTestStore(t, &nowMs, 20)
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Abortable",
		Detail:    "Waits for signal",
		Workspace: "/repo/abort",
	})
	if err != nil {
		t.Fatal(err)
	}
	var seenSignal context.Context
	var mu sync.Mutex
	started := make(chan struct{})
	called := int64(0)
	runGoal := func(ctx context.Context, context AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		atomic.AddInt64(&called, 1)
		mu.Lock()
		seenSignal = context.Signal
		mu.Unlock()
		close(started)
		<-context.Signal.Done()
		return AutonomousRunResult{}, errors.New("aborted by runner stop")
	}
	runner := makeRunner(store, &nowMs, runGoal)
	type resultBox struct {
		result AutonomousHeartbeatTickResult
		err    error
	}
	done := make(chan resultBox, 1)
	go func() {
		result, err := runner.RunOnce()
		done <- resultBox{result, err}
	}()
	<-started
	mu.Lock()
	signalAtStart := seenSignal
	mu.Unlock()
	if signalAtStart.Err() != nil {
		t.Fatal("signal should not be aborted initially")
	}
	runner.Stop()
	resolved := <-done
	if resolved.err != nil {
		t.Fatal(resolved.err)
	}
	if len(resolved.result.Outcomes) != 1 {
		t.Fatalf("outcomes = %d", len(resolved.result.Outcomes))
	}
	outcome := resolved.result.Outcomes[0]
	if outcome.GoalID != goal.ID || outcome.Outcome != OutcomeAborted || !outcome.ReportRecorded {
		t.Fatalf("outcome = %+v", outcome)
	}
	updated := store.GetGoal(goal.ID)
	if updated == nil || updated.RunningSince != nil || updated.ConsecutiveFailures != 1 {
		t.Fatalf("updated = %+v", updated)
	}
	afterStop, err := runner.RunOnce()
	if err != nil {
		t.Fatal(err)
	}
	if afterStop.Skipped == nil || *afterStop.Skipped != "stopped" {
		t.Fatalf("skipped = %v", afterStop.Skipped)
	}
	if atomic.LoadInt64(&called) != 1 {
		t.Fatal("runGoal should be called once")
	}
}

func TestHeartbeatRunnerPromotesQueuedGoalsBeforeSelectingDueGoals(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store := newTestStore(t, &nowMs, 20)
	active, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Active",
		Detail:    "Blocks workspace",
		Workspace: "/repo/queue",
	})
	if err != nil {
		t.Fatal(err)
	}
	queued, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Queued",
		Detail:    "Waits for workspace",
		Workspace: "/repo/queue",
	})
	if err != nil {
		t.Fatal(err)
	}
	if queued.Status != GoalStatusQueued {
		t.Fatalf("queued status = %s", queued.Status)
	}
	if _, err := store.PauseGoal(active.ID); err != nil {
		t.Fatal(err)
	}
	runner := makeRunner(store, &nowMs, func(ctx context.Context, c AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		return AutonomousRunResult{Summary: "promoted run", Evidence: []string{"ran after promotion"}, Progress: true}, nil
	})
	result, err := runner.RunOnce()
	if err != nil {
		t.Fatal(err)
	}
	if len(result.PromotedGoalIDs) != 1 || result.PromotedGoalIDs[0] != queued.ID {
		t.Fatalf("promoted = %v", result.PromotedGoalIDs)
	}
	if len(result.Outcomes) != 1 || result.Outcomes[0].GoalID != queued.ID || result.Outcomes[0].Outcome != OutcomeReported {
		t.Fatalf("outcomes = %+v", result.Outcomes)
	}
	if got := store.GetGoal(queued.ID); got == nil || got.Status != GoalStatusActive {
		t.Fatalf("queued goal = %+v", got)
	}
}

func TestHeartbeatRunnerRecoversInterruptedRunsOnlyThroughRecoverOnStartup(t *testing.T) {
	nowMs := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store := newTestStore(t, &nowMs, 20)
	goal, err := store.AddGoal(AddAutonomousGoalInput{
		Title:     "Interrupted",
		Detail:    "Left running by crash",
		Workspace: "/repo/recover",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClaimRun(goal.ID); err != nil {
		t.Fatal(err)
	}
	called := int64(0)
	runner := makeRunner(store, &nowMs, func(ctx context.Context, c AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		atomic.AddInt64(&called, 1)
		return AutonomousRunResult{Summary: "should not run", Progress: true}, nil
	})
	tick, err := runner.RunOnce()
	if err != nil {
		t.Fatal(err)
	}
	if len(tick.Outcomes) != 0 {
		t.Fatalf("outcomes = %d", len(tick.Outcomes))
	}
	if len(store.ListReports(goal.ID)) != 0 {
		t.Fatal("expected no reports before recovery")
	}
	recovered := runner.RecoverOnStartup()
	if len(recovered) != 1 || recovered[0].ID != goal.ID {
		t.Fatalf("recovered = %+v", recovered)
	}
	reports := store.ListReports(goal.ID)
	if len(reports) != 1 {
		t.Fatalf("reports = %d", len(reports))
	}
	if reports[0].Interrupted == nil || !*reports[0].Interrupted {
		t.Fatal("report should be interrupted")
	}
	if got := store.GetGoal(goal.ID); got == nil || got.RunningSince != nil {
		t.Fatalf("goal = %+v", got)
	}
}

func TestHeartbeatRunnerRunsOnIntervalTicksAndStopsCleanly(t *testing.T) {
	dir := t.TempDir()
	nowMs := time.Now().UnixMilli()
	timerStore, err := NewAutonomousGoalStore(AutonomousGoalStoreOptions{
		Dir:             dir,
		Now:             func() int64 { return time.Now().UnixMilli() },
		IntervalMinutes: f64Ptr(20),
	})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := timerStore.AddGoal(AddAutonomousGoalInput{
		Title:     "Timed",
		Detail:    "Runs from interval",
		Workspace: "/repo/timed",
	})
	if err != nil {
		t.Fatal(err)
	}
	var calls int64
	ran := make(chan struct{}, 1)
	runGoal := func(ctx context.Context, c AutonomousHeartbeatContext) (AutonomousRunResult, error) {
		if atomic.AddInt64(&calls, 1) == 1 {
			select {
			case ran <- struct{}{}:
			default:
			}
		}
		return AutonomousRunResult{Summary: "timer run", Evidence: []string{"timer evidence"}, Progress: true}, nil
	}
	runner := NewAutonomousHeartbeatRunner(AutonomousHeartbeatRunnerOptions{
		Store:      timerStore,
		RunGoal:    runGoal,
		Now:        func() int64 { return time.Now().UnixMilli() },
		TimeZone:   "UTC",
		IntervalMs: int64Ptr(20),
	})
	_ = nowMs
	runner.Start()
	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Fatal("timer did not fire")
	}
	runner.Stop()
	time.Sleep(100 * time.Millisecond)
	if atomic.LoadInt64(&calls) != 1 {
		t.Fatalf("calls after stop = %d", atomic.LoadInt64(&calls))
	}
	manual, err := runner.RunOnce()
	if err != nil {
		t.Fatal(err)
	}
	if manual.Skipped == nil || *manual.Skipped != "stopped" {
		t.Fatalf("skipped = %v", manual.Skipped)
	}
	reports := timerStore.ListReports(goal.ID)
	if len(reports) == 0 || reports[0].Summary != "timer run" {
		t.Fatalf("reports = %+v", reports)
	}
}
