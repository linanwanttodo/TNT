// 自动化触发、受控授权与自触发保护的测试。
package scheduled

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestScheduledStoreEventTriggerValidation(t *testing.T) {
	store, _ := newTestStore(t)
	// 事件与 cron 不能同时存在。
	if _, err := store.Upsert(ScheduledTaskInput{
		Name:      pstr("both"),
		Prompt:    pstr("p"),
		Workspace: pstr("/tmp"),
		Cron:      pstr("0 9 * * *"),
		Event:     pstr("git.push"),
	}); err == nil {
		t.Fatal("expected error with cron and event")
	}
	if _, err := store.Upsert(ScheduledTaskInput{
		Name:      pstr("bad"),
		Prompt:    pstr("p"),
		Workspace: pstr("/tmp"),
		Event:     pstr("has space"),
	}); err == nil {
		t.Fatal("expected error for event name with whitespace")
	}
	if _, err := store.Upsert(ScheduledTaskInput{
		Name:      pstr("wild"),
		Prompt:    pstr("p"),
		Workspace: pstr("/tmp"),
		Event:     pstr("*"),
	}); err == nil {
		t.Fatal("expected error for wildcard-only event name")
	}
	task, err := store.Upsert(ScheduledTaskInput{
		Name:      pstr("on push"),
		Prompt:    pstr("p"),
		Workspace: pstr("/tmp"),
		Event:     pstr("git.*"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if task.Event == nil || *task.Event != "git.*" {
		t.Fatalf("event = %v", task.Event)
	}
	if task.NextRunAt != nil {
		t.Fatalf("event task should have no nextRunAt, got %v", *task.NextRunAt)
	}
	if !IsEventTask(task) {
		t.Fatal("event task should be recognised")
	}
	if !MatchEvent("git.*", "git.push") || MatchEvent("git.*", "deploy") {
		t.Fatal("event pattern matching is wrong")
	}
}

func TestSchedulerPublishesEventToMatchingTaskOnly(t *testing.T) {
	store, dir := newTestStore(t)
	if _, err := store.Upsert(ScheduledTaskInput{
		Name:      pstr("push watcher"),
		Prompt:    pstr("p"),
		Workspace: pstr("/tmp"),
		Event:     pstr("git.*"),
	}); err != nil {
		t.Fatal(err)
	}
	disabled := false
	if _, err := store.Upsert(ScheduledTaskInput{
		Name:      pstr("disabled deploy"),
		Prompt:    pstr("p"),
		Workspace: pstr("/tmp"),
		Event:     pstr("deploy"),
		Enabled:   &disabled,
	}); err != nil {
		t.Fatal(err)
	}
	lock := NewSchedulerLock(dir)
	if !lock.TryAcquire("test") {
		t.Fatal("lock should acquire")
	}
	var mu sync.Mutex
	executed := []string{}
	scheduler := NewScheduler(SchedulerOptions{
		Store: store,
		Lock:  lock,
		Owner: "test",
		Execute: func(task ScheduledTask, trigger string) (TaskExecutionResult, error) {
			mu.Lock()
			executed = append(executed, task.Name+":"+trigger)
			mu.Unlock()
			return TaskExecutionResult{ExitCode: 0}, nil
		},
	})
	triggered, err := scheduler.PublishEvent("git.push")
	if err != nil {
		t.Fatal(err)
	}
	if len(triggered) != 1 {
		t.Fatalf("triggered = %v", triggered)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		count := len(executed)
		mu.Unlock()
		if count > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	got := strings.Join(executed, ",")
	mu.Unlock()
	if got != "push watcher:event" {
		t.Fatalf("executed = %q", got)
	}
	// 禁用或不匹配的事件不触发任何任务。
	if triggered, err := scheduler.PublishEvent("deploy"); err != nil || len(triggered) != 0 {
		t.Fatalf("disabled event triggered = %v, err = %v", triggered, err)
	}
	history := store.History(5)
	if len(history) == 0 || history[0].Trigger != "event" || history[0].Status != "succeeded" {
		t.Fatalf("history = %+v", history)
	}
}

func TestSchedulerPublishEventRequiresLeader(t *testing.T) {
	store, dir := newTestStore(t)
	scheduler := NewScheduler(SchedulerOptions{
		Store: store,
		Lock:  NewSchedulerLock(dir),
		Owner: "follower",
	})
	if _, err := scheduler.PublishEvent("git.push"); !errors.Is(err, ErrSchedulerNotLeader) {
		t.Fatalf("err = %v, want ErrSchedulerNotLeader", err)
	}
}

func TestAuthorizeScheduledRunControlsBypassAndCodeMode(t *testing.T) {
	bypass := "bypassPermissions"
	if _, err := AuthorizeScheduledRun(ScheduledTask{PermissionMode: bypass}, ScheduledAuthorizationPolicy{}); err == nil {
		t.Fatal("bypassPermissions must be refused without host opt-in")
	}
	allowed, err := AuthorizeScheduledRun(ScheduledTask{PermissionMode: bypass}, ScheduledAuthorizationPolicy{AllowBypassPermissions: true})
	if err != nil {
		t.Fatal(err)
	}
	if allowed.PermissionMode != bypass || allowed.CodeMode {
		t.Fatalf("allowed = %+v", allowed)
	}
	if _, err := AuthorizeScheduledRun(ScheduledTask{PermissionMode: "nonsense"}, ScheduledAuthorizationPolicy{}); err == nil {
		t.Fatal("invalid permission mode must be refused")
	}
	legacy := "manual"
	decision, err := AuthorizeScheduledRun(ScheduledTask{PermissionMode: legacy}, ScheduledAuthorizationPolicy{DefaultCodeMode: true})
	if err != nil {
		t.Fatal(err)
	}
	if decision.PermissionMode != "default" || !decision.CodeMode {
		t.Fatalf("decision = %+v", decision)
	}
	off := false
	decision, err = AuthorizeScheduledRun(ScheduledTask{PermissionMode: "auto", CodeMode: &off}, ScheduledAuthorizationPolicy{DefaultCodeMode: true})
	if err != nil {
		t.Fatal(err)
	}
	if decision.CodeMode {
		t.Fatal("task-level Code Mode should override the host default")
	}
}

func TestSchedulerRefusesUnauthorisedBypassRun(t *testing.T) {
	store, dir := newTestStore(t)
	task, err := store.Upsert(ScheduledTaskInput{
		Name:            pstr("danger"),
		Prompt:          pstr("p"),
		Workspace:       pstr("/tmp"),
		IntervalMinutes: pf64(60),
		PermissionMode:  pstr("bypassPermissions"),
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	scheduler := NewScheduler(SchedulerOptions{
		Store: store,
		Lock:  NewSchedulerLock(dir),
		Owner: "test",
		Execute: func(task ScheduledTask, trigger string) (TaskExecutionResult, error) {
			calls++
			return TaskExecutionResult{ExitCode: 0}, nil
		},
	})
	record, err := scheduler.RunTask(*task, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("executor should not run, calls = %d", calls)
	}
	if record.Status != "failed" || record.Error == nil || !strings.Contains(*record.Error, "bypassPermissions") {
		t.Fatalf("record = %+v", record)
	}
	// 宿主显式放行后可以运行。
	scheduler = NewScheduler(SchedulerOptions{
		Store:                  store,
		Lock:                   NewSchedulerLock(dir),
		Owner:                  "test",
		AllowBypassPermissions: true,
		Execute: func(task ScheduledTask, trigger string) (TaskExecutionResult, error) {
			calls++
			return TaskExecutionResult{ExitCode: 0}, nil
		},
	})
	record, err = scheduler.RunTask(*task, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || record.Status != "succeeded" {
		t.Fatalf("calls = %d, record = %+v", calls, record)
	}
}

func TestSchedulerResolvesCodeModeForExecutor(t *testing.T) {
	store, dir := newTestStore(t)
	task, err := store.Upsert(ScheduledTaskInput{
		Name:            pstr("codemode"),
		Prompt:          pstr("p"),
		Workspace:       pstr("/tmp"),
		IntervalMinutes: pf64(60),
	})
	if err != nil {
		t.Fatal(err)
	}
	var seen []bool
	scheduler := NewScheduler(SchedulerOptions{
		Store:           store,
		Lock:            NewSchedulerLock(dir),
		Owner:           "test",
		DefaultCodeMode: true,
		Execute: func(task ScheduledTask, trigger string) (TaskExecutionResult, error) {
			if task.CodeMode == nil {
				t.Fatal("resolved Code Mode should reach the executor")
			}
			seen = append(seen, *task.CodeMode)
			return TaskExecutionResult{ExitCode: 0}, nil
		},
	})
	if _, err := scheduler.RunTask(*task, "manual"); err != nil {
		t.Fatal(err)
	}
	off := false
	task.CodeMode = &off
	if _, err := scheduler.RunTask(*task, "manual"); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || !seen[0] || seen[1] {
		t.Fatalf("seen = %v", seen)
	}
}

func TestSchedulerRecursionGuardBlocksSelfTrigger(t *testing.T) {
	store, dir := newTestStore(t)
	if _, err := store.Upsert(ScheduledTaskInput{
		Name:      pstr("looper"),
		Prompt:    pstr("p"),
		Workspace: pstr("/tmp"),
		Event:     pstr("loop.event"),
	}); err != nil {
		t.Fatal(err)
	}
	lock := NewSchedulerLock(dir)
	if !lock.TryAcquire("test") {
		t.Fatal("lock should acquire")
	}
	var mu sync.Mutex
	calls := 0
	var publishErr error
	var scheduler *Scheduler
	scheduler = NewScheduler(SchedulerOptions{
		Store: store,
		Lock:  lock,
		Owner: "test",
		Execute: func(task ScheduledTask, trigger string) (TaskExecutionResult, error) {
			mu.Lock()
			calls++
			mu.Unlock()
			_, publishErr = scheduler.PublishEvent("loop.event")
			return TaskExecutionResult{ExitCode: 0}, nil
		},
	})
	if _, err := scheduler.PublishEvent("loop.event"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		count := calls
		mu.Unlock()
		if count > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	// 给可能的递归触发留出时间，确认没有第二次运行。
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	finalCalls := calls
	mu.Unlock()
	if finalCalls != 1 {
		t.Fatalf("recursive event triggered %d runs, want 1", finalCalls)
	}
	if !errors.Is(publishErr, ErrRecursiveTrigger) {
		t.Fatalf("publishErr = %v, want ErrRecursiveTrigger", publishErr)
	}
}

func TestSchedulerTickSkipsEventTask(t *testing.T) {
	store, dir := newTestStore(t)
	if _, err := store.Upsert(ScheduledTaskInput{
		Name:      pstr("event only"),
		Prompt:    pstr("p"),
		Workspace: pstr("/tmp"),
		Event:     pstr("build.done"),
	}); err != nil {
		t.Fatal(err)
	}
	lock := NewSchedulerLock(dir)
	if !lock.TryAcquire("test") {
		t.Fatal("lock should acquire")
	}
	calls := 0
	scheduler := NewScheduler(SchedulerOptions{
		Store: store,
		Lock:  lock,
		Owner: "test",
		Execute: func(task ScheduledTask, trigger string) (TaskExecutionResult, error) {
			calls++
			return TaskExecutionResult{ExitCode: 0}, nil
		},
	})
	if err := scheduler.Tick(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if calls != 0 {
		t.Fatalf("event task fired on tick, calls = %d", calls)
	}
	tasks, _ := store.List()
	if len(tasks) != 1 || tasks[0].NextRunAt != nil {
		t.Fatalf("event task should keep a nil nextRunAt: %+v", tasks)
	}
}
