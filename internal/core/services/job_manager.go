// 任务管理门面：工具层创建、列出、停止后台工作的唯一入口，统一转到
// BackgroundJobService 的同一张表与同一并发上限。
//
// 来源：core/services/JobManager.ts
package services

import "os/exec"

// JobManager 是后台任务服务的门面。
type JobManager struct {
	service *BackgroundJobService
}

// NewJobManager 创建任务管理门面；service 为 nil 时使用全局单例。
func NewJobManager(service *BackgroundJobService) *JobManager {
	if service == nil {
		service = BackgroundJobServiceInstance
	}
	return &JobManager{service: service}
}

// JobManagerInstance 是全局单例。
var JobManagerInstance = NewJobManager(nil)

// CreateJob 创建任务。
func (m *JobManager) CreateJob(command string, kind BackgroundJobKind, sessionID string) *BackgroundJob {
	return m.service.CreateJob(command, kind, sessionID)
}

// StartJob 启动任务进程。
func (m *JobManager) StartJob(jobID, shell string, args []string, cwd string) *exec.Cmd {
	return m.service.StartJob(jobID, shell, args, cwd)
}

// CreateJobWithProcess 包装已启动进程。
func (m *JobManager) CreateJobWithProcess(command string, child *exec.Cmd, initialOutput string, kind BackgroundJobKind, sessionID string) *BackgroundJob {
	return m.service.CreateJobWithProcess(command, child, initialOutput, kind, sessionID)
}

// MarkJobRunning 标记任务运行中。
func (m *JobManager) MarkJobRunning(jobID string) { m.service.MarkJobRunning(jobID) }

// RegisterCancelHook 注册取消钩子。
func (m *JobManager) RegisterCancelHook(jobID string, hook func()) {
	m.service.RegisterCancelHook(jobID, hook)
}

// AppendOutput 追加输出。
func (m *JobManager) AppendOutput(jobID, data string) { m.service.AppendOutput(jobID, data) }

// CompleteJob 完成任务。
func (m *JobManager) CompleteJob(jobID string, exitCode int) { m.service.CompleteJob(jobID, exitCode) }

// FailJob 标记失败。
func (m *JobManager) FailJob(jobID, message string) { m.service.FailJob(jobID, message) }

// GetJob 返回任务。
func (m *JobManager) GetJob(jobID string) *BackgroundJob { return m.service.GetJob(jobID) }

// GetJobForSession 返回会话任务。
func (m *JobManager) GetJobForSession(jobID, sessionID string) *BackgroundJob {
	return m.service.GetJobForSession(jobID, sessionID)
}

// GetJobsForSession 返回会话任务列表。
func (m *JobManager) GetJobsForSession(sessionID string) []BackgroundJob {
	return m.service.GetJobsForSession(sessionID)
}

// GetAllJobs 返回全部任务。
func (m *JobManager) GetAllJobs() []BackgroundJob { return m.service.GetAllJobs() }

// GetRunningJobs 返回运行中任务。
func (m *JobManager) GetRunningJobs() []BackgroundJob { return m.service.GetRunningJobs() }

// GetRunningJobCount 返回运行中任务数。
func (m *JobManager) GetRunningJobCount() int { return m.service.GetRunningJobCount() }

// RefreshJob 刷新轮询任务。
func (m *JobManager) RefreshJob(jobID, sessionID string) (*BackgroundJob, error) {
	return m.service.RefreshJob(jobID, sessionID)
}

// CancelJob 取消任务。
func (m *JobManager) CancelJob(jobID, sessionID string) bool {
	return m.service.CancelJob(jobID, sessionID)
}

// KillAllJobs 终止全部任务。
func (m *JobManager) KillAllJobs() { m.service.KillAllJobs() }

// Subscribe 订阅变化。
func (m *JobManager) Subscribe(listener func()) func() { return m.service.Subscribe(listener) }

// GetVersion 返回版本号。
func (m *JobManager) GetVersion() int { return m.service.GetVersion() }
