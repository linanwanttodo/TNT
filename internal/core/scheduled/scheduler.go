// 本地调度器：只在宿主进程存活时触发（VS Code 扩展宿主、打开的 CLI TUI
// 或 `tnt schedule daemon`）。没有云端组件；没有任何进程运行时任务不会触发，
// 错过的运行由 missedPolicy 决定：skip 记录一条跳过记录后继续，
// run-once 无论错过多少次都只补跑一次。
//
// 来源：core/scheduled/scheduler.ts
package scheduled

import (
	"fmt"
	"sync"
	"time"
)

// TaskExecutionResult 是执行器返回的结果。
type TaskExecutionResult struct {
	ExitCode   int
	SessionID  *string
	OutputTail *string
}

// TaskExecutor 执行一次任务。
type TaskExecutor func(task ScheduledTask, trigger string) (TaskExecutionResult, error)

// SchedulerLockLike 是调度器需要的锁接口。
type SchedulerLockLike interface {
	IsHeld() bool
	TryAcquire(owner string) bool
	Heartbeat(owner string)
	Release()
}

// SchedulerOptions 是调度器选项。
type SchedulerOptions struct {
	Store         *ScheduledStore
	Lock          SchedulerLockLike
	Owner         string
	Execute       TaskExecutor
	OnRunFinished func(record RunRecord)
	TickMs        *int64
	Now           func() time.Time
	// AllowBypassPermissions 放行 bypassPermissions 模式；默认关闭。
	AllowBypassPermissions bool
	// DefaultCodeMode 是任务未配置 Code Mode 时采用的默认开关。
	DefaultCodeMode bool
}

// Scheduler 是本地定时任务调度器。
type Scheduler struct {
	opts       SchedulerOptions
	store      *ScheduledStore
	lock       SchedulerLockLike
	now        func() time.Time
	mu         sync.Mutex
	timer      *time.Timer
	retryTimer *time.Timer
	stopCh     chan struct{}
	retryCh    chan struct{}
	running    map[string]bool
	activeRuns map[uint64]chan struct{}
	runSeq     uint64
	// triggerDepth 记录正在运行的任务数，非零时拒绝事件触发以防止递归。
	triggerDepth int
}

// NewScheduler 构造调度器。
func NewScheduler(opts SchedulerOptions) *Scheduler {
	store := opts.Store
	if store == nil {
		store = NewScheduledStore()
	}
	lock := opts.Lock
	if lock == nil {
		lock = NewSchedulerLock()
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Scheduler{
		opts:       opts,
		store:      store,
		lock:       lock,
		now:        now,
		running:    map[string]bool{},
		activeRuns: map[uint64]chan struct{}{},
	}
}

// IsLeader 报告本调度器是否持有锁。
func (s *Scheduler) IsLeader() bool {
	return s.lock.IsHeld()
}

func (s *Scheduler) tickMs() int64 {
	if s.opts.TickMs != nil {
		return *s.opts.TickMs
	}
	return 20_000
}

// Start 尝试成为领导者并开始轮询；拿不到锁时定时重试并返回 false。
func (s *Scheduler) Start() bool {
	interval := s.tickMs()
	if !s.lock.TryAcquire(s.opts.Owner) {
		s.mu.Lock()
		if s.retryTimer == nil {
			stopCh := make(chan struct{})
			s.retryCh = stopCh
			timer := time.NewTimer(time.Duration(interval) * time.Millisecond)
			s.retryTimer = timer
			s.mu.Unlock()
			go func() {
				for {
					select {
					case <-stopCh:
						return
					case <-timer.C:
						if s.lock.TryAcquire(s.opts.Owner) {
							s.mu.Lock()
							if s.retryTimer == timer {
								s.retryTimer = nil
								s.retryCh = nil
							}
							s.mu.Unlock()
							s.activate(interval)
							return
						}
						timer.Reset(time.Duration(interval) * time.Millisecond)
					}
				}
			}()
			return false
		}
		s.mu.Unlock()
		return false
	}
	s.activate(interval)
	return true
}

func (s *Scheduler) activate(interval int64) {
	s.recoverMissed()
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
	}
	if s.stopCh != nil {
		close(s.stopCh)
	}
	stopCh := make(chan struct{})
	s.stopCh = stopCh
	timer := time.NewTimer(time.Duration(interval) * time.Millisecond)
	s.timer = timer
	s.mu.Unlock()
	go func() {
		for {
			select {
			case <-stopCh:
				return
			case <-timer.C:
				s.lock.Heartbeat(s.opts.Owner)
				_ = s.Tick()
				timer.Reset(time.Duration(interval) * time.Millisecond)
			}
		}
	}()
	go func() { _ = s.Tick() }()
}

// Stop 停止定时器；有进行中的任务时等它们结束后再释放单实例锁，
// 避免另一个宿主启动后重复运行同一任务。
func (s *Scheduler) Stop() {
	s.mu.Lock()
	if s.retryTimer != nil {
		s.retryTimer.Stop()
		s.retryTimer = nil
	}
	if s.retryCh != nil {
		close(s.retryCh)
		s.retryCh = nil
	}
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.stopCh != nil {
		close(s.stopCh)
		s.stopCh = nil
	}
	active := make([]chan struct{}, 0, len(s.activeRuns))
	for _, done := range s.activeRuns {
		active = append(active, done)
	}
	s.mu.Unlock()
	if len(active) == 0 {
		s.lock.Release()
		return
	}
	go func() {
		for _, done := range active {
			<-done
		}
		s.lock.Release()
	}()
}

// recoverMissed 启动时对每个启用任务应用一次错过运行策略。
func (s *Scheduler) recoverMissed() {
	now := s.now()
	tasks, err := s.store.List()
	if err != nil {
		return
	}
	for _, task := range tasks {
		if !task.Enabled || IsEventTask(&task) || task.NextRunAt == nil || *task.NextRunAt == "" {
			continue
		}
		due, err := time.Parse(time.RFC3339Nano, *task.NextRunAt)
		if err != nil {
			continue
		}
		if due.After(now) {
			continue
		}
		// 计划时间在最后 90 秒内（刚过）时由 tick() 处理，不算错过。
		if now.Sub(due) < 90*time.Second {
			continue
		}
		if task.MissedPolicy == MissedPolicyRunOnce {
			_ = s.startTask(task, "missed-catchup")
		} else {
			nowIso := formatTimeISO(now)
			errText := fmt.Sprintf("missed slot %s while no host was running; policy=skip", *task.NextRunAt)
			record := RunRecord{
				TaskID:     task.ID,
				TaskName:   task.Name,
				StartedAt:  nowIso,
				FinishedAt: &nowIso,
				Status:     "skipped-missed",
				Trigger:    "schedule",
				Error:      &errText,
			}
			s.store.AppendHistory(record)
			if s.opts.OnRunFinished != nil {
				s.opts.OnRunFinished(record)
			}
			next := formatTimeISO(ComputeNextRun(&task, now))
			_, _ = s.store.Patch(task.ID, ScheduledTaskPatch{NextRunAt: &next})
		}
	}
}

// Tick 检查并触发到期任务。
func (s *Scheduler) Tick() error {
	if !s.lock.IsHeld() {
		return nil
	}
	now := s.now()
	tasks, err := s.store.List()
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if !task.Enabled || IsEventTask(&task) {
			continue
		}
		s.mu.Lock()
		busy := s.running[task.ID]
		s.mu.Unlock()
		if busy {
			continue
		}
		if task.NextRunAt == nil || *task.NextRunAt == "" {
			next := formatTimeISO(ComputeNextRun(&task, now))
			_, _ = s.store.Patch(task.ID, ScheduledTaskPatch{NextRunAt: &next})
			continue
		}
		due, err := time.Parse(time.RFC3339Nano, *task.NextRunAt)
		if err != nil {
			continue
		}
		if !due.After(now) {
			_ = s.startTask(task, "schedule")
		}
	}
	return nil
}

// startTask 同步登记运行状态后异步执行：登记先于返回，避免启动恢复与首个
// tick 同时看到同一个到期任务而重复触发。
func (s *Scheduler) startTask(task ScheduledTask, trigger string) error {
	s.mu.Lock()
	if s.running[task.ID] {
		s.mu.Unlock()
		return fmt.Errorf("task %s is already running", task.Name)
	}
	// Tick 的任务清单是锁外读的快照：上一轮运行可能已经把 nextRunAt 推到未来并结束，
	// 快照里还是旧的到期时间。拿锁后按存储里的最新计划复核，避免同一槽位跑两次。
	if tasks, err := s.store.List(); err == nil {
		for _, current := range tasks {
			if current.ID != task.ID || current.NextRunAt == nil || *current.NextRunAt == "" {
				continue
			}
			if due, parseErr := time.Parse(time.RFC3339Nano, *current.NextRunAt); parseErr == nil && due.After(s.now()) {
				s.mu.Unlock()
				return nil
			}
		}
	}
	s.running[task.ID] = true
	s.runSeq++
	seq := s.runSeq
	done := make(chan struct{})
	s.activeRuns[seq] = done
	s.mu.Unlock()
	go func() {
		defer func() {
			s.mu.Lock()
			delete(s.activeRuns, seq)
			s.mu.Unlock()
			close(done)
		}()
		s.executeTask(task, trigger)
	}()
	return nil
}

// RunTask 运行一个任务，返回完整运行记录。
func (s *Scheduler) RunTask(task ScheduledTask, trigger string) (RunRecord, error) {
	return s.runTask(task, trigger)
}

func (s *Scheduler) runTask(task ScheduledTask, trigger string) (RunRecord, error) {
	s.mu.Lock()
	if s.running[task.ID] {
		s.mu.Unlock()
		return RunRecord{}, fmt.Errorf("task %s is already running", task.Name)
	}
	s.running[task.ID] = true
	s.mu.Unlock()
	done := make(chan struct{})
	s.mu.Lock()
	s.runSeq++
	seq := s.runSeq
	s.activeRuns[seq] = done
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.activeRuns, seq)
		s.mu.Unlock()
		close(done)
	}()
	return s.executeTask(task, trigger), nil
}

func (s *Scheduler) authorizationPolicy() ScheduledAuthorizationPolicy {
	return ScheduledAuthorizationPolicy{
		AllowBypassPermissions: s.opts.AllowBypassPermissions,
		DefaultCodeMode:        s.opts.DefaultCodeMode,
	}
}

func (s *Scheduler) executeTask(task ScheduledTask, trigger string) RunRecord {
	startedAt := s.now()
	startedIso := formatTimeISO(startedAt)
	record := RunRecord{
		TaskID:    task.ID,
		TaskName:  task.Name,
		StartedAt: startedIso,
		Status:    "running",
		Trigger:   trigger,
	}
	s.store.AppendHistory(record)
	// 执行前先推进 nextRunAt：运行中崩溃不会在重启后重复触发同一个槽位。
	patch := ScheduledTaskPatch{LastRunAt: &startedIso}
	if task.Enabled {
		next := formatTimeISO(ComputeNextRun(&task, startedAt))
		patch.NextRunAt = &next
	}
	_, _ = s.store.Patch(task.ID, patch)
	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				record.Status = "failed"
				message := fmt.Sprint(recovered)
				record.Error = &message
			}
			finished := formatTimeISO(s.now())
			record.FinishedAt = &finished
			s.mu.Lock()
			delete(s.running, task.ID)
			s.mu.Unlock()
			s.store.AppendHistory(record)
			if s.opts.OnRunFinished != nil {
				s.opts.OnRunFinished(record)
			}
		}()
		authorization, authErr := AuthorizeScheduledRun(task, s.authorizationPolicy())
		if authErr != nil {
			record.Status = "failed"
			message := authErr.Error()
			record.Error = &message
			return
		}
		task.PermissionMode = authorization.PermissionMode
		codeMode := authorization.CodeMode
		task.CodeMode = &codeMode
		if s.opts.Execute == nil {
			record.Status = "succeeded"
			zero := 0
			record.ExitCode = &zero
			return
		}
		result, err := func() (TaskExecutionResult, error) {
			s.beginTrigger()
			defer s.endTrigger()
			return s.opts.Execute(task, trigger)
		}()
		if err != nil {
			record.Status = "failed"
			message := err.Error()
			record.Error = &message
			return
		}
		exitCode := result.ExitCode
		record.ExitCode = &exitCode
		if result.SessionID != nil {
			value := *result.SessionID
			record.SessionID = &value
		}
		if result.OutputTail != nil {
			tail := *result.OutputTail
			if len(tail) > 2000 {
				tail = tail[len(tail)-2000:]
			}
			record.OutputTail = &tail
		}
		if exitCode == 0 {
			record.Status = "succeeded"
		} else {
			record.Status = "failed"
			message := fmt.Sprintf("exit code %d", exitCode)
			record.Error = &message
		}
	}()
	return record
}
