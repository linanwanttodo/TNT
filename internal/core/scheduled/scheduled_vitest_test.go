// 定时任务包的翻译测试（对应 TS core/scheduled/scheduled.vitest.ts）。
//
// 来源：core/scheduled/scheduled.vitest.ts
package scheduled

import (
	coretest "github.com/linanwanttodo/TNT/internal/core/test"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

func pstr(v string) *string   { return &v }
func pf64(v float64) *float64 { return &v }

func sortedKeys(set map[int]bool) []int {
	out := make([]int, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

func intsEqual(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCronParsingParsesStepsRangesListsAndNames(t *testing.T) {
	spec, err := ParseCron("*/15 9-17 * jan-mar mon-fri")
	if err != nil {
		t.Fatal(err)
	}
	if got := sortedKeys(spec.Minute); !intsEqual(got, []int{0, 15, 30, 45}) {
		t.Fatalf("minute = %v", got)
	}
	if !(spec.Hour[9] && spec.Hour[17] && !spec.Hour[18]) {
		t.Fatal("hour set mismatch")
	}
	if got := sortedKeys(spec.Month); !intsEqual(got, []int{1, 2, 3}) {
		t.Fatalf("month = %v", got)
	}
	if got := sortedKeys(spec.DayOfWeek); !intsEqual(got, []int{1, 2, 3, 4, 5}) {
		t.Fatalf("dayOfWeek = %v", got)
	}
}

func TestCronParsingRejectsInvalidExpressions(t *testing.T) {
	for _, expr := range []string{"* * * *", "61 * * * *", "*/0 * * * *", "5-2 * * * *"} {
		if _, err := ParseCron(expr); err == nil {
			t.Fatalf("expected error for %q", expr)
		}
	}
}

func TestCronComputesNextRunInTimezone(t *testing.T) {
	// 09:00 Asia/Shanghai == 01:00 UTC。
	spec, err := ParseCron("0 9 * * *")
	if err != nil {
		t.Fatal(err)
	}
	from, _ := time.Parse(time.RFC3339, "2026-12-19T00:30:00Z")
	next, err := NextCronRun(spec, from, "Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	if got := next.UTC().Format("2006-01-02T15:04:05.000Z"); got != "2026-12-19T01:00:00.000Z" {
		t.Fatalf("next = %s", got)
	}
	after, err := NextCronRun(spec, next, "Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	if got := after.UTC().Format("2006-01-02T15:04:05.000Z"); got != "2026-12-20T01:00:00.000Z" {
		t.Fatalf("after = %s", got)
	}
}

func TestCronDomDowBothRestrictedMeansEitherMatches(t *testing.T) {
	// 每月 1 日或周一 00:00 UTC。2026-12-19 是周六；下一个周一是 2026-12-21。
	spec, err := ParseCron("0 0 1 * mon")
	if err != nil {
		t.Fatal(err)
	}
	from, _ := time.Parse(time.RFC3339, "2026-12-19T12:00:00Z")
	next, err := NextCronRun(spec, from, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if got := next.UTC().Format("2006-01-02T15:04:05.000Z"); got != "2026-12-21T00:00:00.000Z" {
		t.Fatalf("next = %s", got)
	}
}

func TestSchedulePreviewProjectsNextThreeCronRuns(t *testing.T) {
	from, _ := time.Parse(time.RFC3339, "2026-12-18T02:00:00Z")
	runs, err := PreviewSchedule(SchedulePreviewInput{
		Cron:     "0 9 * * mon-fri",
		TimeZone: "Asia/Shanghai",
		From:     &from,
		Count:    intPtr(3),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"2026-12-21T01:00:00.000Z", "2026-12-22T01:00:00.000Z", "2026-12-23T01:00:00.000Z"}
	if strings.Join(runs, ",") != strings.Join(want, ",") {
		t.Fatalf("runs = %v", runs)
	}
}

func TestSchedulePreviewProjectsIntervalRunsAndRejectsInvalid(t *testing.T) {
	from, _ := time.Parse(time.RFC3339, "2026-12-18T00:00:00Z")
	runs, err := PreviewSchedule(SchedulePreviewInput{
		IntervalMinutes: pf64(45),
		From:            &from,
		Count:           intPtr(3),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"2026-12-18T00:45:00.000Z", "2026-12-18T01:30:00.000Z", "2026-12-18T02:15:00.000Z"}
	if strings.Join(runs, ",") != strings.Join(want, ",") {
		t.Fatalf("runs = %v", runs)
	}
	if _, err := PreviewSchedule(SchedulePreviewInput{}); err == nil {
		t.Fatal("expected error for empty schedule")
	}
	if _, err := PreviewSchedule(SchedulePreviewInput{Cron: "61 * * * *"}); err == nil {
		t.Fatal("expected error for invalid cron")
	}
	if _, err := PreviewSchedule(SchedulePreviewInput{Cron: "* * * * *", TimeZone: "Nowhere/Nope"}); err == nil {
		t.Fatal("expected error for invalid timezone")
	}
}

func intPtr(v int) *int       { return &v }
func int64Ptr(v int64) *int64 { return &v }

func newTestStore(t *testing.T) (*ScheduledStore, string) {
	t.Helper()
	dir := t.TempDir()
	return NewScheduledStore(dir), dir
}

func TestScheduledStorePersistsTasksWith600PermissionsAndComputesNextRun(t *testing.T) {
	store, dir := newTestStore(t)
	task, err := store.Upsert(ScheduledTaskInput{
		Name:      pstr("daily"),
		Prompt:    pstr("hi"),
		Workspace: pstr("/tmp"),
		Cron:      pstr("0 9 * * *"),
		TimeZone:  pstr("UTC"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if task.PermissionMode != "auto" {
		t.Fatalf("permissionMode = %s", task.PermissionMode)
	}
	if task.NextRunAt == nil || *task.NextRunAt == "" {
		t.Fatal("nextRunAt should be set")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, "tasks.json"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %o", info.Mode().Perm())
		}
	}
	reloaded, err := NewScheduledStore(dir).List()
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded) != 1 {
		t.Fatalf("tasks = %d", len(reloaded))
	}
}

func TestScheduledStoreValidatesExactlyOneTrigger(t *testing.T) {
	store, _ := newTestStore(t)
	if _, err := store.Upsert(ScheduledTaskInput{
		Name:      pstr("x"),
		Prompt:    pstr("p"),
		Workspace: pstr("/tmp"),
	}); err == nil {
		t.Fatal("expected error with no trigger")
	}
	if _, err := store.Upsert(ScheduledTaskInput{
		Name:            pstr("x"),
		Prompt:          pstr("p"),
		Workspace:       pstr("/tmp"),
		Cron:            pstr("* * * * *"),
		IntervalMinutes: pf64(5),
	}); err == nil {
		t.Fatal("expected error with both triggers")
	}
}

func TestScheduledStoreSavingSameNewTaskTwiceUpdatesInsteadOfDuplicating(t *testing.T) {
	store, _ := newTestStore(t)
	input := ScheduledTaskInput{
		Name:      pstr("daily"),
		Prompt:    pstr("hi"),
		Workspace: pstr("/tmp"),
		Cron:      pstr("0 9 * * *"),
		TimeZone:  pstr("UTC"),
	}
	first, err := store.Upsert(input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Upsert(input)
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID {
		t.Fatalf("ids differ: %s vs %s", first.ID, second.ID)
	}
	tasks, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 {
		t.Fatalf("tasks = %d", len(tasks))
	}
}

func TestSchedulerLockPreventsSecondLeaderAndTakesOverStaleLock(t *testing.T) {
	dir := t.TempDir()
	a := NewSchedulerLock(dir)
	b := NewSchedulerLock(dir)
	if !a.TryAcquire("a") {
		t.Fatal("a should acquire")
	}
	if b.TryAcquire("b") {
		t.Fatal("b should not acquire")
	}
	a.Release()
	if !b.TryAcquire("b") {
		t.Fatal("b should acquire after release")
	}
	b.Release()
	// 死进程 pid 的锁是过期的。
	payload := `{"pid":99999999,"owner":"dead","at":` + itoa64(time.Now().UnixMilli()) + `}`
	if err := os.WriteFile(filepath.Join(dir, "scheduler.lock"), []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	if !NewSchedulerLock(dir).TryAcquire("c") {
		t.Fatal("c should take over stale lock")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "scheduler.lock.") {
			t.Fatalf("stale lock artifact left behind: %s", entry.Name())
		}
	}
}

func itoa64(value int64) string {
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

func TestSchedulerMissedPolicySkipRecordsAndRunOnceExecutesOnce(t *testing.T) {
	store, dir := newTestStore(t)
	past := time.Now().Add(-time.Hour).UTC().Format("2006-01-02T15:04:05.000Z")
	skip, err := store.Upsert(ScheduledTaskInput{
		Name:            pstr("skip"),
		Prompt:          pstr("p"),
		Workspace:       pstr("/tmp"),
		IntervalMinutes: pf64(60),
		MissedPolicy:    pstr("skip"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Patch(skip.ID, ScheduledTaskPatch{NextRunAt: &past}); err != nil {
		t.Fatal(err)
	}
	once, err := store.Upsert(ScheduledTaskInput{
		Name:            pstr("once"),
		Prompt:          pstr("p"),
		Workspace:       pstr("/tmp"),
		IntervalMinutes: pf64(60),
		MissedPolicy:    pstr("run-once"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Patch(once.ID, ScheduledTaskPatch{NextRunAt: &past}); err != nil {
		t.Fatal(err)
	}

	executed := []string{}
	scheduler := NewScheduler(SchedulerOptions{
		Store: store,
		Lock:  NewSchedulerLock(dir),
		Owner: "test",
		Execute: func(task ScheduledTask, trigger string) (TaskExecutionResult, error) {
			executed = append(executed, task.Name)
			return TaskExecutionResult{ExitCode: 0}, nil
		},
	})
	if !scheduler.Start() {
		t.Fatal("scheduler.start() should return true")
	}
	// 定时器触发受调度影响，轮询等到补跑历史写出再停。
	coretest.WaitFor(t, 5*time.Second, "补跑任务写出历史", func() bool {
		for _, record := range store.History(10) {
			if record.TaskName == "once" && record.Status == "succeeded" {
				return true
			}
		}
		return false
	})
	scheduler.Stop()

	if strings.Join(executed, ",") != "once" {
		t.Fatalf("executed = %v", executed)
	}
	history := store.History(10)
	sawSkipped, sawSucceeded := false, false
	for _, record := range history {
		if record.TaskName == "skip" && record.Status == "skipped-missed" {
			sawSkipped = true
		}
		if record.TaskName == "once" && record.Status == "succeeded" && record.Trigger == "missed-catchup" {
			sawSucceeded = true
		}
	}
	if !sawSkipped {
		t.Fatal("missing skipped-missed history")
	}
	if !sawSucceeded {
		t.Fatal("missing succeeded missed-catchup history")
	}
	tasks, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		if task.NextRunAt == nil {
			t.Fatalf("task %s has no nextRunAt", task.Name)
		}
		next, err := time.Parse(time.RFC3339Nano, *task.NextRunAt)
		if err != nil {
			t.Fatal(err)
		}
		if !next.After(time.Now()) {
			t.Fatalf("task %s nextRunAt not in future: %s", task.Name, *task.NextRunAt)
		}
	}
}

func TestSchedulerFollowerPromotesItselfOnceLeaderLockReleased(t *testing.T) {
	dir := t.TempDir()
	store := NewScheduledStore(dir)
	leader := NewSchedulerLock(dir)
	if !leader.TryAcquire("leader") {
		t.Fatal("leader should acquire")
	}
	follower := NewScheduler(SchedulerOptions{
		Store: store,
		Lock:  NewSchedulerLock(dir),
		Owner: "follower",
		Execute: func(task ScheduledTask, trigger string) (TaskExecutionResult, error) {
			return TaskExecutionResult{ExitCode: 0}, nil
		},
		TickMs: int64Ptr(20),
	})
	if follower.Start() {
		t.Fatal("follower should not start as leader")
	}
	leader.Release()
	coretest.WaitFor(t, 5*time.Second, "follower 抢占到领导权", follower.IsLeader)
	follower.Stop()
}

func TestSchedulerDueTaskFiresOnTickAndAdvancesNextRunBeforeExecution(t *testing.T) {
	store, dir := newTestStore(t)
	task, err := store.Upsert(ScheduledTaskInput{
		Name:            pstr("due"),
		Prompt:          pstr("p"),
		Workspace:       pstr("/tmp"),
		IntervalMinutes: pf64(30),
	})
	if err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(-time.Second).UTC().Format("2006-01-02T15:04:05.000Z")
	if _, err := store.Patch(task.ID, ScheduledTaskPatch{NextRunAt: &due}); err != nil {
		t.Fatal(err)
	}
	var nextDuringRun string
	scheduler := NewScheduler(SchedulerOptions{
		Store: store,
		Lock:  NewSchedulerLock(dir),
		Owner: "test",
		Execute: func(task ScheduledTask, trigger string) (TaskExecutionResult, error) {
			tasks, _ := store.List()
			if len(tasks) > 0 && tasks[0].NextRunAt != nil {
				nextDuringRun = *tasks[0].NextRunAt
			}
			tail := "done"
			return TaskExecutionResult{ExitCode: 0, OutputTail: &tail}, nil
		},
	})
	scheduler.Start()
	coretest.WaitFor(t, 5*time.Second, "到期任务执行完成", func() bool {
		history := store.History(5)
		return nextDuringRun != "" && len(history) > 0 && history[0].Status == "succeeded"
	})
	scheduler.Stop()
	next, err := time.Parse(time.RFC3339Nano, nextDuringRun)
	if err != nil {
		t.Fatalf("nextDuringRun = %q", nextDuringRun)
	}
	if !next.After(time.Now()) {
		t.Fatalf("nextRunAt not advanced: %s", nextDuringRun)
	}
	history := store.History(5)
	if len(history) == 0 || history[0].Status != "succeeded" {
		t.Fatalf("history = %+v", history)
	}
}
