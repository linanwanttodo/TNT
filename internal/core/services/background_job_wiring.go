// 把后台作业单例接到工具层（TS 里 tools 直接 import BackgroundJobService，Go 用钩子）。
package services

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

type backgroundJobManagerAdapter struct{}

func (backgroundJobManagerAdapter) CreateJob(command, kind, sessionID string) *tools.BackgroundJobHandle {
	job := BackgroundJobServiceInstance.CreateJob(command, BackgroundJobKind(kind), sessionID)
	if job == nil {
		return nil
	}
	return &tools.BackgroundJobHandle{ID: job.ID}
}

func (backgroundJobManagerAdapter) StartJob(jobID, shell string, args []string, cwd string) bool {
	return BackgroundJobServiceInstance.StartJob(jobID, shell, args, cwd) != nil
}

func (backgroundJobManagerAdapter) MarkJobRunning(jobID string) {
	BackgroundJobServiceInstance.MarkJobRunning(jobID)
}

func (backgroundJobManagerAdapter) RegisterCancelHook(jobID string, hook func()) {
	BackgroundJobServiceInstance.RegisterCancelHook(jobID, hook)
}

func (backgroundJobManagerAdapter) AppendOutput(jobID, data string) {
	BackgroundJobServiceInstance.AppendOutput(jobID, data)
}

func (backgroundJobManagerAdapter) CompleteJob(jobID string, exitCode int) {
	BackgroundJobServiceInstance.CompleteJob(jobID, exitCode)
}

func (backgroundJobManagerAdapter) FailJob(jobID string, err string) {
	BackgroundJobServiceInstance.FailJob(jobID, err)
}

type backgroundJobReaderAdapter struct{}

func toToolBackgroundJob(job BackgroundJob) tools.BackgroundJob {
	converted := tools.BackgroundJob{
		ID:        job.ID,
		Status:    string(job.Status),
		Command:   job.Command,
		Output:    job.Output,
		StartTime: job.StartTime,
		ExitCode:  job.ExitCode,
		Error:     job.Error,
		HasEnd:    job.EndTime != nil,
	}
	if job.EndTime != nil {
		converted.EndTime = *job.EndTime
	}
	return converted
}

func (backgroundJobReaderAdapter) GetJobsForSession(sessionID string) []tools.BackgroundJob {
	jobs := BackgroundJobServiceInstance.GetJobsForSession(sessionID)
	out := make([]tools.BackgroundJob, 0, len(jobs))
	for _, job := range jobs {
		out = append(out, toToolBackgroundJob(job))
	}
	return out
}

func (backgroundJobReaderAdapter) RefreshJob(_ context.Context, jobID, sessionID string) *tools.BackgroundJob {
	job, err := BackgroundJobServiceInstance.RefreshJob(jobID, sessionID)
	if err != nil || job == nil {
		return nil
	}
	converted := toToolBackgroundJob(*job)
	return &converted
}

func init() {
	tools.SetJobManagerHook(func() tools.JobManagerPort { return backgroundJobManagerAdapter{} })
	tools.SetBackgroundJobServiceHook(func() tools.BackgroundJobServicePort { return backgroundJobReaderAdapter{} })
}
