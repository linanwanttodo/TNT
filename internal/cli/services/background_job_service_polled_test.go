// 轮询型后台任务：每次轮询替换输出、进程结束即完成、轮询失败即失败、
// 按会话取消且取消后不再轮询；单任务停止走所有者 cancel。
// 来源：extensions/cli/src/services/backgroundJobService.polled.test.ts
package services

import (
	"errors"
	"testing"
	"time"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func intPtrVal(v int) *int { return &v }

func pollerFrom(results []coreservices.PolledJobResult, cancel func() error) coreservices.PolledJob {
	index := 0
	return coreservices.PolledJob{
		Poll: func() (coreservices.PolledJobResult, error) {
			if index >= len(results) {
				return coreservices.PolledJobResult{}, errors.New("polled too many times")
			}
			next := results[index]
			index++
			return next, nil
		},
		Cancel: cancel,
	}
}

func waitUntil(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !condition() {
		t.Fatalf("condition not met within %s", timeout)
	}
}

func TestBackgroundJobServicePolled(t *testing.T) {
	t.Run("replaces output on each poll and completes when the process exits", func(t *testing.T) {
		service := coreservices.NewBackgroundJobService()
		job := service.RegisterPolledJob("sleep 1", pollerFrom([]coreservices.PolledJobResult{
			{Done: false, Output: "line 1\n"},
			{Done: true, Output: "line 1\nline 2\n", ExitCode: intPtrVal(0)},
		}, nil), "session-1", "", "")
		if job == nil {
			t.Fatalf("expected job")
		}
		if job.Status != coreservices.BackgroundJobRunning {
			t.Fatalf("expected running, got %q", job.Status)
		}

		first, err := service.RefreshJob(job.ID, "")
		if err != nil {
			t.Fatalf("refresh failed: %v", err)
		}
		if first.Status != "running" || first.Output != "line 1\n" || first.ExitCode != nil {
			t.Fatalf("unexpected first refresh: %+v", first)
		}
		second, err := service.RefreshJob(job.ID, "")
		if err != nil {
			t.Fatalf("refresh failed: %v", err)
		}
		if second.Status != "completed" || second.Output != "line 1\nline 2\n" || second.ExitCode == nil || *second.ExitCode != 0 {
			t.Fatalf("unexpected second refresh: %+v", second)
		}
	})

	t.Run("fails a job when polling throws", func(t *testing.T) {
		service := coreservices.NewBackgroundJobService()
		job := service.RegisterPolledJob("sleep 1", coreservices.PolledJob{
			Poll: func() (coreservices.PolledJobResult, error) {
				return coreservices.PolledJobResult{}, errors.New("terminal is gone")
			},
		}, "session-1", "", "")
		updated, err := service.RefreshJob(job.ID, "")
		if err != nil {
			t.Fatalf("refresh failed: %v", err)
		}
		if updated.Status != "failed" || updated.Error != "terminal is gone" {
			t.Fatalf("unexpected result: %+v", updated)
		}
	})

	t.Run("cancels only the named session's terminals", func(t *testing.T) {
		service := coreservices.NewBackgroundJobService()
		cancelACalled := make(chan struct{}, 1)
		cancelBCalled := make(chan struct{}, 1)
		pollA := pollerFrom([]coreservices.PolledJobResult{{Done: false, Output: ""}}, func() error {
			select {
			case cancelACalled <- struct{}{}:
			default:
			}
			return nil
		})
		pollB := pollerFrom([]coreservices.PolledJobResult{{Done: false, Output: ""}}, func() error {
			select {
			case cancelBCalled <- struct{}{}:
			default:
			}
			return nil
		})
		a := service.RegisterPolledJob("a", pollA, "session-a", "", "")
		b := service.RegisterPolledJob("b", pollB, "session-b", "", "")

		service.CancelPolledJobs("session-a")

		waitUntil(t, time.Second, func() bool { return len(cancelACalled) == 1 })
		if len(cancelBCalled) != 0 {
			t.Fatalf("session-b cancel must not be called")
		}
		if got := service.GetJob(a.ID); got == nil || got.Status != "cancelled" {
			t.Fatalf("a should be cancelled, got %+v", got)
		}
		if got := service.GetJob(b.ID); got == nil || got.Status != "running" {
			t.Fatalf("b should still be running, got %+v", got)
		}
		// 已取消的任务不得再次轮询，终端已经消失。
		refreshed, err := service.RefreshJob(a.ID, "")
		if err != nil {
			t.Fatalf("refresh failed: %v", err)
		}
		if refreshed == nil || refreshed.Status != "cancelled" {
			t.Fatalf("expected cancelled, got %+v", refreshed)
		}

		service.CancelPolledJobs("")
		waitUntil(t, time.Second, func() bool { return len(cancelBCalled) == 1 })
		if got := service.GetJob(b.ID); got == nil || got.Status != "cancelled" {
			t.Fatalf("b should be cancelled, got %+v", got)
		}
	})

	t.Run("stopping one background job calls the owner's cancel and only that job", func(t *testing.T) {
		service := coreservices.NewBackgroundJobService()
		cancelACalled := make(chan struct{}, 1)
		cancelBCalled := make(chan struct{}, 1)
		a := service.RegisterPolledJob("a", pollerFrom([]coreservices.PolledJobResult{{Done: false, Output: ""}}, func() error {
			select {
			case cancelACalled <- struct{}{}:
			default:
			}
			return nil
		}), "session-1", "", "")
		b := service.RegisterPolledJob("b", pollerFrom([]coreservices.PolledJobResult{{Done: false, Output: ""}}, func() error {
			select {
			case cancelBCalled <- struct{}{}:
			default:
			}
			return nil
		}), "session-1", "", "")

		if !service.CancelJob(a.ID, "") {
			t.Fatalf("cancel should succeed")
		}
		waitUntil(t, time.Second, func() bool { return len(cancelACalled) == 1 })
		if len(cancelBCalled) != 0 {
			t.Fatalf("b cancel must not be called")
		}
		if got := service.GetJob(a.ID); got == nil || got.Status != "cancelled" {
			t.Fatalf("a should be cancelled, got %+v", got)
		}
		if got := service.GetJob(b.ID); got == nil || got.Status != "running" {
			t.Fatalf("b should still be running, got %+v", got)
		}
	})

	t.Run("keeps a finished job's outcome instead of rewriting it cancelled", func(t *testing.T) {
		service := coreservices.NewBackgroundJobService()
		job := service.RegisterPolledJob("done", pollerFrom([]coreservices.PolledJobResult{
			{Done: true, Output: "ok", ExitCode: intPtrVal(0)},
		}, nil), "session-1", "", "")
		if _, err := service.RefreshJob(job.ID, ""); err != nil {
			t.Fatalf("refresh failed: %v", err)
		}
		if got := service.GetJob(job.ID); got == nil || got.Status != "completed" {
			t.Fatalf("expected completed, got %+v", got)
		}

		if service.CancelJob(job.ID, "") {
			t.Fatalf("cancel should return false for completed job")
		}
		if got := service.GetJob(job.ID); got == nil || got.Status != "completed" {
			t.Fatalf("status should stay completed, got %+v", got)
		}
		if service.CancelJob("missing", "") {
			t.Fatalf("cancel should return false for missing job")
		}
	})
}
