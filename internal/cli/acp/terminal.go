// 编辑器终端里的命令：进程归客户端所有，代理通过 ACP 读取输出与退出码。
// 超时仍在运行的命令不被杀死，而是变成可轮询的后台任务，编辑器终端保持打开。
//
// 来源：extensions/cli/src/acp/terminal.ts
package acp

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

const outputByteLimit = 200_000

// TerminalRunOptions 是一终端命令的输入（对应 core/terminal/runner 的同名接口）。
type TerminalRunOptions struct {
	Shell     string
	Args      []string
	Cwd       string
	TimeoutMs int
	SessionID string
}

// TerminalRunResult 是命令结果。
type TerminalRunResult struct {
	Output          string
	ExitCode        *int
	Signal          *string
	TimedOut        bool
	BackgroundJobID string
}

// TerminalRunner 是终端运行器接口。
type TerminalRunner interface {
	Run(options TerminalRunOptions, signal context.Context) (TerminalRunResult, error)
	Dispose() error
}

// PolledJobResult 是一次轮询的结果。
type PolledJobResult struct {
	Done     bool
	Output   string
	ExitCode *int
	Signal   *string
}

// PolledJobHooks 是后台任务的轮询与取消钩子。
type PolledJobHooks struct {
	Poll   func() (PolledJobResult, error)
	Cancel func() error
}

// AcpBackgroundJob 是一个轮询式后台任务。
type AcpBackgroundJob struct {
	ID       string
	Command  string
	Status   string // running | completed | failed | cancelled
	Output   string
	ExitCode *int
	Signal   *string
	hooks    PolledJobHooks
}

// AcpBackgroundJobService 是后台任务注册表的最小实现。
// shortcut: core/services/BackgroundJobService（batch 16）未落盘，这里实现终端所需的
// 注册/刷新/取消子集；落盘后改为调用 services.BackgroundJobService。
type AcpBackgroundJobService struct {
	mu          sync.Mutex
	jobs        map[string]*AcpBackgroundJob
	order       []string
	sessionJobs map[string][]string
	counter     int
}

// NewACPBackgroundJobService 创建任务服务。
func NewACPBackgroundJobService() *AcpBackgroundJobService {
	return &AcpBackgroundJobService{
		jobs:        map[string]*AcpBackgroundJob{},
		sessionJobs: map[string][]string{},
	}
}

const maxAcpBackgroundJobs = 16

// RegisterPolledJob 注册一个轮询式后台任务；达到上限时返回 nil。
func (s *AcpBackgroundJobService) RegisterPolledJob(command string, hooks PolledJobHooks, sessionID, initialOutput string) *AcpBackgroundJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.jobs) >= maxAcpBackgroundJobs {
		return nil
	}
	s.counter++
	id := "job-" + strconv.Itoa(s.counter)
	job := &AcpBackgroundJob{
		ID:      id,
		Command: command,
		Status:  "running",
		Output:  initialOutput,
		hooks:   hooks,
	}
	s.jobs[id] = job
	s.order = append(s.order, id)
	if sessionID != "" {
		s.sessionJobs[sessionID] = append(s.sessionJobs[sessionID], id)
	}
	return job
}

// GetJob 返回任务当前状态的副本。
func (s *AcpBackgroundJobService) GetJob(id string) *AcpBackgroundJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	job := s.jobs[id]
	if job == nil {
		return nil
	}
	copy := *job
	return &copy
}

// RefreshJob 轮询任务一次并更新状态。
func (s *AcpBackgroundJobService) RefreshJob(id string) (*AcpBackgroundJob, error) {
	s.mu.Lock()
	job := s.jobs[id]
	if job == nil {
		s.mu.Unlock()
		return nil, nil
	}
	status := job.Status
	hooks := job.hooks
	s.mu.Unlock()
	if status != "running" {
		return s.GetJob(id), nil
	}
	result, err := hooks.Poll()
	if err != nil {
		s.mu.Lock()
		if job.Status == "running" {
			job.Status = "failed"
		}
		copy := *job
		s.mu.Unlock()
		return &copy, err
	}
	s.mu.Lock()
	if job.Status == "running" {
		job.Output = result.Output
		if result.Done {
			job.Status = "completed"
			job.ExitCode = result.ExitCode
			job.Signal = result.Signal
		}
	}
	copy := *job
	s.mu.Unlock()
	return &copy, nil
}

// CancelPolledJobs 取消某个会话拥有的全部轮询任务。
func (s *AcpBackgroundJobService) CancelPolledJobs(sessionID string) error {
	s.mu.Lock()
	ids := append([]string(nil), s.sessionJobs[sessionID]...)
	delete(s.sessionJobs, sessionID)
	s.mu.Unlock()
	for _, id := range ids {
		s.mu.Lock()
		job := s.jobs[id]
		if job == nil || job.Status != "running" {
			s.mu.Unlock()
			continue
		}
		job.Status = "cancelled"
		hooks := job.hooks
		s.mu.Unlock()
		if hooks.Cancel != nil {
			_ = hooks.Cancel()
		}
	}
	return nil
}

// AcpTerminalRunnerOptions 是终端运行器选项。
type AcpTerminalRunnerOptions struct {
	Jobs *AcpBackgroundJobService
	// CoreJobs 是宿主后台作业服务；设置后超时命令登记到它名下，
	// CheckBackgroundJob 等工具才能按 job id 轮询到。
	CoreJobs *coreservices.BackgroundJobService
}

type acpTerminalRunner struct {
	client    ACPClient
	sessionID string
	jobs      *AcpBackgroundJobService
	coreJobs  *coreservices.BackgroundJobService
}

// CreateAcpTerminalRunner 创建基于 ACP 客户端终端的运行器。
func CreateAcpTerminalRunner(client ACPClient, sessionID string, options ...AcpTerminalRunnerOptions) TerminalRunner {
	jobs := (*AcpBackgroundJobService)(nil)
	coreJobs := (*coreservices.BackgroundJobService)(nil)
	if len(options) > 0 && options[0].Jobs != nil {
		jobs = options[0].Jobs
	} else {
		jobs = NewACPBackgroundJobService()
	}
	if len(options) > 0 && options[0].CoreJobs != nil {
		coreJobs = options[0].CoreJobs
	}
	return &acpTerminalRunner{client: client, sessionID: sessionID, jobs: jobs, coreJobs: coreJobs}
}

func mapString(m map[string]any, key string) string {
	if value, ok := m[key].(string); ok {
		return value
	}
	return ""
}

func mapInt(m map[string]any, key string) *int {
	switch value := m[key].(type) {
	case float64:
		n := int(value)
		return &n
	case int:
		n := value
		return &n
	}
	return nil
}

func mapStringPtr(m map[string]any, key string) *string {
	if value, ok := m[key].(string); ok {
		return &value
	}
	return nil
}

func (r *acpTerminalRunner) Run(options TerminalRunOptions, signal context.Context) (TerminalRunResult, error) {
	if signal == nil {
		signal = context.Background()
	}
	created, err := r.client.Request(signal, "terminal/create", map[string]any{
		"sessionId":       r.sessionID,
		"command":         options.Shell,
		"args":            options.Args,
		"cwd":             options.Cwd,
		"outputByteLimit": outputByteLimit,
	})
	if err != nil {
		return TerminalRunResult{}, err
	}
	createdMap, _ := created.(map[string]any)
	terminalID := mapString(createdMap, "terminalId")

	var releaseMu sync.Mutex
	released := false
	release := func() {
		releaseMu.Lock()
		already := released
		released = true
		releaseMu.Unlock()
		if already {
			return
		}
		_, _ = r.client.Request(context.Background(), "terminal/release", map[string]any{
			"sessionId":  r.sessionID,
			"terminalId": terminalID,
		})
	}

	readOutput := func() string {
		output, err := r.client.Request(signal, "terminal/output", map[string]any{
			"sessionId":  r.sessionID,
			"terminalId": terminalID,
		})
		if err != nil {
			return ""
		}
		outputMap, _ := output.(map[string]any)
		return mapString(outputMap, "output")
	}

	background := false
	waitCtx, cancelWait := context.WithCancel(context.Background())
	defer cancelWait()

	type waitResult struct {
		value any
		err   error
	}
	waitCh := make(chan waitResult, 1)
	go func() {
		value, err := r.client.Request(waitCtx, "terminal/wait_for_exit", map[string]any{
			"sessionId":  r.sessionID,
			"terminalId": terminalID,
		})
		waitCh <- waitResult{value: value, err: err}
	}()

	timeout := time.Duration(options.TimeoutMs) * time.Millisecond
	var timer *time.Timer
	var timeoutCh <-chan time.Time
	if timeout > 0 {
		timer = time.NewTimer(timeout)
		timeoutCh = timer.C
		defer timer.Stop()
	}

	defer func() {
		cancelWait()
		if !background {
			release()
		}
	}()

	select {
	case result := <-waitCh:
		if result.err != nil {
			// TS 中失败只会在 readOutput 的 catch 里体现；这里把错误返给调用方。
			return TerminalRunResult{}, result.err
		}
		exitMap, _ := result.value.(map[string]any)
		return TerminalRunResult{
			Output:   readOutput(),
			ExitCode: mapInt(exitMap, "exitCode"),
			Signal:   mapStringPtr(exitMap, "signal"),
			TimedOut: false,
		}, nil
	case <-timeoutCh:
		cancelWait()
		output := readOutput()
		command := strings.Join(append([]string{options.Shell}, options.Args...), " ")
		if r.coreJobs != nil {
			job := r.coreJobs.RegisterPolledJob(command, coreservices.PolledJob{
				Poll: func() (coreservices.PolledJobResult, error) {
					current, err := r.client.Request(context.Background(), "terminal/output", map[string]any{
						"sessionId":  r.sessionID,
						"terminalId": terminalID,
					})
					if err != nil {
						return coreservices.PolledJobResult{}, err
					}
					currentMap, _ := current.(map[string]any)
					if exit, ok := currentMap["exitStatus"].(map[string]any); ok && exit != nil {
						release()
						return coreservices.PolledJobResult{
							Done:     true,
							Output:   mapString(currentMap, "output"),
							ExitCode: mapInt(exit, "exitCode"),
							Signal:   mapStringPtr(exit, "signal"),
						}, nil
					}
					return coreservices.PolledJobResult{Done: false, Output: mapString(currentMap, "output")}, nil
				},
				Cancel: func() error {
					_, _ = r.client.Request(context.Background(), "terminal/kill", map[string]any{
						"sessionId":  r.sessionID,
						"terminalId": terminalID,
					})
					release()
					return nil
				},
			}, r.sessionID, output, coreservices.BackgroundJobPolled)
			if job != nil {
				background = true
				return TerminalRunResult{
					Output:          output,
					TimedOut:        true,
					BackgroundJobID: job.ID,
				}, nil
			}
		}
		job := r.jobs.RegisterPolledJob(command, PolledJobHooks{
			Poll: func() (PolledJobResult, error) {
				current, err := r.client.Request(context.Background(), "terminal/output", map[string]any{
					"sessionId":  r.sessionID,
					"terminalId": terminalID,
				})
				if err != nil {
					return PolledJobResult{}, err
				}
				currentMap, _ := current.(map[string]any)
				if exit, ok := currentMap["exitStatus"].(map[string]any); ok && exit != nil {
					release()
					return PolledJobResult{
						Done:     true,
						Output:   mapString(currentMap, "output"),
						ExitCode: mapInt(exit, "exitCode"),
						Signal:   mapStringPtr(exit, "signal"),
					}, nil
				}
				return PolledJobResult{Done: false, Output: mapString(currentMap, "output")}, nil
			},
			Cancel: func() error {
				_, _ = r.client.Request(context.Background(), "terminal/kill", map[string]any{
					"sessionId":  r.sessionID,
					"terminalId": terminalID,
				})
				release()
				return nil
			},
		}, r.sessionID, output)
		if job != nil {
			background = true
			return TerminalRunResult{
				Output:          output,
				TimedOut:        true,
				BackgroundJobID: job.ID,
			}, nil
		}
		_, _ = r.client.Request(context.Background(), "terminal/kill", map[string]any{
			"sessionId":  r.sessionID,
			"terminalId": terminalID,
		})
		return TerminalRunResult{Output: output, TimedOut: true}, nil
	case <-signal.Done():
		return TerminalRunResult{}, signal.Err()
	}
}

func (r *acpTerminalRunner) Dispose() error {
	return r.jobs.CancelPolledJobs(r.sessionID)
}
