// 后台任务服务：启动、跟踪、限制并发数并清理后台进程；支持轮询型外部任务
// （如编辑器终端）与脱离常驻 shell 的任务取消钩子，并按会话隔离可见性。
//
// 来源：core/services/BackgroundJobService.ts
package services

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// BackgroundJobStatus 是后台任务状态。
type BackgroundJobStatus = string

const (
	BackgroundJobPending   BackgroundJobStatus = "pending"
	BackgroundJobRunning   BackgroundJobStatus = "running"
	BackgroundJobCompleted BackgroundJobStatus = "completed"
	BackgroundJobFailed    BackgroundJobStatus = "failed"
	BackgroundJobCancelled BackgroundJobStatus = "cancelled"
)

// BackgroundJobKind 是任务来源类型。
type BackgroundJobKind = string

const (
	BackgroundJobShell   BackgroundJobKind = "shell"
	BackgroundJobMonitor BackgroundJobKind = "monitor"
	BackgroundJobPolled  BackgroundJobKind = "polled"
)

// BackgroundJob 是一个后台任务记录。
type BackgroundJob struct {
	ID        string              `json:"id"`
	Status    BackgroundJobStatus `json:"status"`
	Kind      BackgroundJobKind   `json:"kind"`
	Command   string              `json:"command"`
	Output    string              `json:"output"`
	ExitCode  *int                `json:"exitCode"`
	StartTime time.Time           `json:"startTime"`
	EndTime   *time.Time          `json:"endTime"`
	Error     string              `json:"error,omitempty"`
	SessionID string              `json:"sessionId,omitempty"`
}

const (
	maxConcurrentJobs = 5
	maxOutputLines    = 1000
)

// PolledJobResult 是轮询任务的一次结果。
type PolledJobResult struct {
	Done     bool    `json:"done"`
	Output   string  `json:"output"`
	ExitCode *int    `json:"exitCode,omitempty"`
	Signal   *string `json:"signal,omitempty"`
	Error    string  `json:"error,omitempty"`
}

// PolledJob 是外部持有的任务（轮询替代输出捕获）。
type PolledJob struct {
	Poll   func() (PolledJobResult, error)
	Cancel func() error
}

type polledEntry struct {
	sessionID string
	job       PolledJob
}

var backgroundExitHookOnce sync.Once

// BackgroundJobService 管理后台任务与进程。
type BackgroundJobService struct {
	mu          sync.Mutex
	jobs        map[string]*BackgroundJob
	processes   map[string]*exec.Cmd
	polled      map[string]polledEntry
	cancelHooks map[string]func()
	listeners   map[uintptr]func()
	version     int
	jobCounter  int
}

// NewBackgroundJobService 创建后台任务服务。
func NewBackgroundJobService() *BackgroundJobService {
	service := &BackgroundJobService{
		jobs:        map[string]*BackgroundJob{},
		processes:   map[string]*exec.Cmd{},
		polled:      map[string]polledEntry{},
		cancelHooks: map[string]func(){},
		listeners:   map[uintptr]func(){},
	}
	backgroundExitHookOnce.Do(func() {
		utils.RegisterShutdownCallback("background-jobs", func() {
			service.KillAllJobs()
		})
	})
	return service
}

// BackgroundJobServiceInstance 是全局单例。
var BackgroundJobServiceInstance = NewBackgroundJobService()

func (s *BackgroundJobService) notifyLocked() {
	s.version++
	for _, listener := range s.listeners {
		listener()
	}
}

// Subscribe 订阅任务列表变化。
func (s *BackgroundJobService) Subscribe(listener func()) func() {
	s.mu.Lock()
	key := funcPointer(listener)
	s.listeners[key] = listener
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		delete(s.listeners, key)
		s.mu.Unlock()
	}
}

// GetVersion 返回版本号。
func (s *BackgroundJobService) GetVersion() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.version
}

func (s *BackgroundJobService) runningCountLocked() int {
	count := 0
	for _, job := range s.jobs {
		if job.Status == BackgroundJobRunning || job.Status == BackgroundJobPending {
			count++
		}
	}
	return count
}

// CreateJob 创建一个 pending 任务；并发超限返回 nil。
func (s *BackgroundJobService) CreateJob(command string, kind BackgroundJobKind, sessionID string) *BackgroundJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runningCountLocked() >= maxConcurrentJobs {
		util.GetLogger().Warn("Cannot create background job: limit of " + itoa(maxConcurrentJobs) + " reached")
		return nil
	}
	if kind == "" {
		kind = BackgroundJobShell
	}
	s.jobCounter++
	id := "bg-" + itoa(s.jobCounter) + "-" + itoa64(time.Now().UnixMilli())
	job := &BackgroundJob{
		ID:        id,
		Status:    BackgroundJobPending,
		Kind:      kind,
		Command:   command,
		Output:    "",
		ExitCode:  nil,
		StartTime: time.Now(),
		EndTime:   nil,
		SessionID: sessionID,
	}
	s.jobs[id] = job
	s.notifyLocked()
	return cloneJob(job)
}

func itoa64(value int64) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	if negative {
		return "-" + string(digits)
	}
	return string(digits)
}

// StartJob 启动任务进程并收集输出。
func (s *BackgroundJobService) StartJob(jobID, shell string, args []string, cwd string) *exec.Cmd {
	s.mu.Lock()
	job, ok := s.jobs[jobID]
	if !ok {
		s.mu.Unlock()
		util.GetLogger().Error("Cannot start job " + jobID + ": job not found")
		return nil
	}
	job.Status = BackgroundJobRunning
	s.mu.Unlock()

	cmd := exec.Command(shell, args...)
	cmd.Dir = cwd
	prepareBackgroundCommand(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		s.FailJob(jobID, err.Error())
		return nil
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		s.FailJob(jobID, err.Error())
		return nil
	}
	if err := cmd.Start(); err != nil {
		s.FailJob(jobID, err.Error())
		return nil
	}
	s.mu.Lock()
	s.processes[jobID] = cmd
	s.notifyLocked()
	s.mu.Unlock()
	attachOutputReaders(s, jobID, stdout, stderr, cmd)
	return cmd
}

func attachOutputReaders(s *BackgroundJobService, jobID string, stdout, stderr io.Reader, cmd *exec.Cmd) {
	readLines := func(reader io.Reader) {
		scanner := bufio.NewScanner(reader)
		scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
		for scanner.Scan() {
			s.AppendOutput(jobID, scanner.Text()+"\n")
		}
	}
	go readLines(stdout)
	go readLines(stderr)
	go func() {
		err := cmd.Wait()
		code := 0
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				code = exitErr.ExitCode()
			} else {
				s.FailJob(jobID, err.Error())
				return
			}
		}
		s.CompleteJob(jobID, code)
	}()
}

// CreateJobWithProcess 包装一个已启动的进程。
func (s *BackgroundJobService) CreateJobWithProcess(command string, child *exec.Cmd, existingOutput string, kind BackgroundJobKind, sessionID string) *BackgroundJob {
	s.mu.Lock()
	if s.runningCountLocked() >= maxConcurrentJobs {
		s.mu.Unlock()
		util.GetLogger().Warn("Cannot create background job: limit of " + itoa(maxConcurrentJobs) + " reached")
		return nil
	}
	if kind == "" {
		kind = BackgroundJobShell
	}
	s.jobCounter++
	id := "bg-" + itoa(s.jobCounter) + "-" + itoa64(time.Now().UnixMilli())
	job := &BackgroundJob{
		ID: id, Status: BackgroundJobRunning, Kind: kind, Command: command, Output: existingOutput,
		StartTime: time.Now(), SessionID: sessionID,
	}
	s.jobs[id] = job
	s.processes[id] = child
	s.notifyLocked()
	s.mu.Unlock()
	if stdout, err := child.StdoutPipe(); err == nil {
		if stderr, err := child.StderrPipe(); err == nil {
			attachOutputReaders(s, id, stdout, stderr, child)
		}
	}
	return cloneJob(job)
}

// RegisterPolledJob 注册外部轮询任务。
func (s *BackgroundJobService) RegisterPolledJob(command string, job PolledJob, sessionID string, existingOutput string, kind BackgroundJobKind) *BackgroundJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runningCountLocked() >= maxConcurrentJobs {
		util.GetLogger().Warn("Cannot create background job: limit of " + itoa(maxConcurrentJobs) + " reached")
		return nil
	}
	if kind == "" {
		kind = BackgroundJobShell
	}
	s.jobCounter++
	id := "bg-" + itoa(s.jobCounter) + "-" + itoa64(time.Now().UnixMilli())
	created := &BackgroundJob{
		ID: id, Status: BackgroundJobRunning, Kind: kind, Command: command, Output: existingOutput,
		StartTime: time.Now(), SessionID: sessionID,
	}
	s.jobs[id] = created
	s.polled[id] = polledEntry{sessionID: sessionID, job: job}
	s.notifyLocked()
	return cloneJob(created)
}

// RefreshJob 读取前刷新轮询任务；带 sessionID 时他会话任务视为不存在。
func (s *BackgroundJobService) RefreshJob(jobID, sessionID string) (*BackgroundJob, error) {
	s.mu.Lock()
	job, exists := s.jobs[jobID]
	if sessionID != "" && (!exists || job.SessionID != sessionID) {
		s.mu.Unlock()
		return nil, nil
	}
	entry, polled := s.polled[jobID]
	if !exists || !polled {
		s.mu.Unlock()
		if exists {
			return cloneJob(job), nil
		}
		return nil, nil
	}
	if job.Status != BackgroundJobRunning && job.Status != BackgroundJobPending {
		s.mu.Unlock()
		return cloneJob(job), nil
	}
	s.mu.Unlock()
	result, err := entry.job.Poll()
	if err != nil {
		s.FailJob(jobID, err.Error())
	} else {
		s.setOutput(jobID, result.Output)
		if result.Error != "" {
			s.FailJob(jobID, result.Error)
		} else if result.Done {
			code := 0
			if result.ExitCode != nil {
				code = *result.ExitCode
			} else if result.Signal != nil && *result.Signal != "" {
				code = 1
			}
			s.CompleteJob(jobID, code)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if current, ok := s.jobs[jobID]; ok {
		return cloneJob(current), nil
	}
	return nil, nil
}

// CancelPolledJobs 停止轮询任务（可按会话过滤）。
func (s *BackgroundJobService) CancelPolledJobs(sessionID string) {
	s.mu.Lock()
	targets := map[string]polledEntry{}
	for id, entry := range s.polled {
		if sessionID == "" || entry.sessionID == sessionID {
			targets[id] = entry
			delete(s.polled, id)
		}
	}
	s.mu.Unlock()
	for id, entry := range targets {
		if entry.job.Cancel != nil {
			_ = entry.job.Cancel()
		}
		s.CancelJob(id, "")
	}
}

func (s *BackgroundJobService) setOutput(jobID, output string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[jobID]
	if !ok {
		return
	}
	lines := strings.Split(output, "\n")
	if len(lines) > maxOutputLines {
		output = strings.Join(lines[len(lines)-maxOutputLines:], "\n")
	}
	job.Output = output
}

// AppendOutput 追加输出并保留最近 1000 行。
func (s *BackgroundJobService) AppendOutput(jobID, data string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[jobID]
	if !ok {
		return
	}
	job.Output += data
	lines := strings.Split(job.Output, "\n")
	if len(lines) > maxOutputLines {
		job.Output = strings.Join(lines[len(lines)-maxOutputLines:], "\n")
	}
}

// CompleteJob 标记任务完成/失败。
func (s *BackgroundJobService) CompleteJob(jobID string, exitCode int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[jobID]
	if !ok || job.Status == BackgroundJobCancelled {
		return
	}
	if exitCode == 0 {
		job.Status = BackgroundJobCompleted
	} else {
		job.Status = BackgroundJobFailed
	}
	code := exitCode
	job.ExitCode = &code
	end := time.Now()
	job.EndTime = &end
	delete(s.processes, jobID)
	delete(s.polled, jobID)
	delete(s.cancelHooks, jobID)
	s.notifyLocked()
}

// FailJob 标记任务失败并记录错误。
func (s *BackgroundJobService) FailJob(jobID, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[jobID]
	if !ok || job.Status == BackgroundJobCancelled {
		return
	}
	job.Status = BackgroundJobFailed
	job.Error = message
	end := time.Now()
	job.EndTime = &end
	delete(s.processes, jobID)
	delete(s.polled, jobID)
	delete(s.cancelHooks, jobID)
	s.notifyLocked()
}

// MarkJobRunning 把 pending 任务标为 running。
func (s *BackgroundJobService) MarkJobRunning(jobID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[jobID]
	if !ok || job.Status != BackgroundJobPending {
		return
	}
	job.Status = BackgroundJobRunning
	s.notifyLocked()
}

// RegisterCancelHook 注册任务取消钩子（无自有进程的任务）。
func (s *BackgroundJobService) RegisterCancelHook(jobID string, hook func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelHooks[jobID] = hook
}

// CancelJob 停止单个任务；带 sessionID 时只允许所属会话取消。
func (s *BackgroundJobService) CancelJob(jobID, sessionID string) bool {
	s.mu.Lock()
	job, ok := s.jobs[jobID]
	if !ok {
		s.mu.Unlock()
		return false
	}
	if sessionID != "" && job.SessionID != sessionID {
		s.mu.Unlock()
		return false
	}
	if job.Status != BackgroundJobRunning && job.Status != BackgroundJobPending {
		s.mu.Unlock()
		return false
	}
	process := s.processes[jobID]
	if process != nil {
		terminateJobProcess(process, true)
		delete(s.processes, jobID)
	}
	polled, hasPolled := s.polled[jobID]
	if hasPolled {
		delete(s.polled, jobID)
		if polled.job.Cancel != nil {
			go func() {
				if err := polled.job.Cancel(); err != nil {
					util.GetLogger().Warn("Background job "+jobID+" could not be cancelled", map[string]any{"error": err.Error()})
					s.mu.Lock()
					s.polled[jobID] = polled
					if current, ok := s.jobs[jobID]; ok {
						current.Status = BackgroundJobRunning
						current.EndTime = nil
						s.notifyLocked()
					}
					s.mu.Unlock()
				}
			}()
		}
	}
	job.Status = BackgroundJobCancelled
	end := time.Now()
	job.EndTime = &end
	if hook, ok := s.cancelHooks[jobID]; ok {
		delete(s.cancelHooks, jobID)
		s.mu.Unlock()
		hook()
		s.mu.Lock()
	}
	s.notifyLocked()
	s.mu.Unlock()
	return true
}

func cloneJob(job *BackgroundJob) *BackgroundJob {
	if job == nil {
		return nil
	}
	copied := *job
	if job.ExitCode != nil {
		code := *job.ExitCode
		copied.ExitCode = &code
	}
	if job.EndTime != nil {
		end := *job.EndTime
		copied.EndTime = &end
	}
	return &copied
}

// GetJob 返回任务（不限制会话）。
func (s *BackgroundJobService) GetJob(jobID string) *BackgroundJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneJob(s.jobs[jobID])
}

// GetJobForSession 返回属于会话的任务。
func (s *BackgroundJobService) GetJobForSession(jobID, sessionID string) *BackgroundJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	job := s.jobs[jobID]
	if job == nil || job.SessionID != sessionID {
		return nil
	}
	return cloneJob(job)
}

// GetJobsForSession 返回会话启动的任务列表，按创建顺序排列（对应 TS 对象的插入顺序）。
func (s *BackgroundJobService) GetJobsForSession(sessionID string) []BackgroundJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := []BackgroundJob{}
	for _, job := range s.jobs {
		if job.SessionID == sessionID {
			result = append(result, *cloneJob(job))
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if !result[i].StartTime.Equal(result[j].StartTime) {
			return result[i].StartTime.Before(result[j].StartTime)
		}
		return jobCounterFromID(result[i].ID) < jobCounterFromID(result[j].ID)
	})
	return result
}

// jobCounterFromID 提取 bg-<n>-<ms> 里的创建序号，用于同一时间戳下的稳定排序。
func jobCounterFromID(id string) int {
	parts := strings.Split(id, "-")
	if len(parts) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(parts[1])
	return n
}

// GetRunningJobs 返回 running/pending 任务。
func (s *BackgroundJobService) GetRunningJobs() []BackgroundJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := []BackgroundJob{}
	for _, job := range s.jobs {
		if job.Status == BackgroundJobRunning || job.Status == BackgroundJobPending {
			result = append(result, *cloneJob(job))
		}
	}
	return result
}

// GetAllJobs 返回全部任务。
func (s *BackgroundJobService) GetAllJobs() []BackgroundJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := []BackgroundJob{}
	for _, job := range s.jobs {
		result = append(result, *cloneJob(job))
	}
	return result
}

// GetRunningJobCount 返回运行中任务数。
func (s *BackgroundJobService) GetRunningJobCount() int {
	return len(s.GetRunningJobs())
}

// KillAllJobs 终止全部进程与轮询任务（进程退出时调用）。
func (s *BackgroundJobService) KillAllJobs() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for jobID, process := range s.processes {
		terminateJobProcess(process, false)
		if job, ok := s.jobs[jobID]; ok {
			job.Status = BackgroundJobCancelled
			end := time.Now()
			job.EndTime = &end
		}
	}
	s.processes = map[string]*exec.Cmd{}
	for jobID, entry := range s.polled {
		if entry.job.Cancel != nil {
			go func(cancel func() error) { _ = cancel() }(entry.job.Cancel)
		}
		if job, ok := s.jobs[jobID]; ok {
			job.Status = BackgroundJobCancelled
			end := time.Now()
			job.EndTime = &end
		}
	}
	s.polled = map[string]polledEntry{}
	for jobID, hook := range s.cancelHooks {
		hook()
		if job, ok := s.jobs[jobID]; ok {
			job.Status = BackgroundJobCancelled
			end := time.Now()
			job.EndTime = &end
		}
	}
	s.cancelHooks = map[string]func(){}
	// 退出时进程即将结束，清空任务表避免关闭后仍占着并发名额（测试重复运行也靠它隔离）。
	s.jobs = map[string]*BackgroundJob{}
	s.notifyLocked()
}

var _ = os.Getpid
