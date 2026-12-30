// 后台任务会话归属：进程级单例在宿主机上跑多个会话，
// 会话 B 不得读取、列出、轮询或取消会话 A 的后台任务。
// 来源：extensions/cli/src/services/backgroundJobService.session.test.ts
package services

import (
	"testing"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func TestBackgroundJobServiceSessionOwnership(t *testing.T) {
	t.Run("scopes listing and lookup to the owning session", func(t *testing.T) {
		service := coreservices.NewBackgroundJobService()
		a := service.CreateJob("echo a", "shell", "session-a")
		b := service.CreateJob("echo b", "shell", "session-b")
		unowned := service.CreateJob("echo orphan", "shell", "")

		if got := service.GetJobsForSession("session-a"); len(got) != 1 || got[0].ID != a.ID {
			t.Fatalf("session-a jobs: %+v", got)
		}
		if got := service.GetJobsForSession("session-b"); len(got) != 1 || got[0].ID != b.ID {
			t.Fatalf("session-b jobs: %+v", got)
		}
		if got := service.GetJobForSession(a.ID, "session-a"); got == nil || got.ID != a.ID {
			t.Fatalf("expected session-a job, got %+v", got)
		}
		if got := service.GetJobForSession(a.ID, "session-b"); got != nil {
			t.Fatalf("session-b must not see session-a job")
		}
		// 没有会话上下文创建的任务不属于任何会话。
		if got := service.GetJobForSession(unowned.ID, "session-a"); got != nil {
			t.Fatalf("unowned job must not be visible")
		}
	})

	t.Run("refreshJob hides and does not poll another session's job", func(t *testing.T) {
		service := coreservices.NewBackgroundJobService()
		polled := false
		job := service.RegisterPolledJob("cat secret", coreservices.PolledJob{
			Poll: func() (coreservices.PolledJobResult, error) {
				polled = true
				return coreservices.PolledJobResult{Done: true, Output: "secret output\n", ExitCode: intPtrVal(0)}, nil
			},
		}, "session-a", "", "")

		foreign, err := service.RefreshJob(job.ID, "session-b")
		if err != nil {
			t.Fatalf("refresh failed: %v", err)
		}
		if foreign != nil {
			t.Fatalf("session-b must not see session-a job")
		}
		if polled {
			t.Fatalf("poll must not be called for foreign session")
		}

		own, err := service.RefreshJob(job.ID, "session-a")
		if err != nil {
			t.Fatalf("refresh failed: %v", err)
		}
		if own == nil || own.Output != "secret output\n" {
			t.Fatalf("unexpected own refresh: %+v", own)
		}
	})

	t.Run("cancelJob refuses another session's job and leaves it running", func(t *testing.T) {
		service := coreservices.NewBackgroundJobService()
		job := service.RegisterPolledJob("sleep 60", coreservices.PolledJob{
			Poll: func() (coreservices.PolledJobResult, error) {
				return coreservices.PolledJobResult{Done: false, Output: ""}, nil
			},
			Cancel: func() error { return nil },
		}, "session-a", "", "")

		if service.CancelJob(job.ID, "session-b") {
			t.Fatalf("session-b must not cancel session-a job")
		}
		if got := service.GetJob(job.ID); got == nil || got.Status != "running" {
			t.Fatalf("job should remain running, got %+v", got)
		}

		if !service.CancelJob(job.ID, "session-a") {
			t.Fatalf("session-a should cancel its job")
		}
		if got := service.GetJob(job.ID); got == nil || got.Status != "cancelled" {
			t.Fatalf("job should be cancelled, got %+v", got)
		}
	})

	t.Run("records the owner on polled jobs", func(t *testing.T) {
		service := coreservices.NewBackgroundJobService()
		job := service.RegisterPolledJob("ls", coreservices.PolledJob{
			Poll: func() (coreservices.PolledJobResult, error) {
				return coreservices.PolledJobResult{Done: false, Output: ""}, nil
			},
		}, "session-a", "", "")
		if job.SessionID != "session-a" {
			t.Fatalf("expected session-a, got %q", job.SessionID)
		}
		if got := service.GetJobsForSession("session-a"); len(got) != 1 {
			t.Fatalf("expected 1 job, got %d", len(got))
		}
	})
}
