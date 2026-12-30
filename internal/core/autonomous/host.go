// 宿主侧自主目标运行器：持有领导者锁（与定时任务共用同一单实例契约）、
// 拿到锁后做一次启动恢复、每次 tick 前检查电池策略。
// 电量极低时跳过 tick 而不改变任何目标：电量恢复后下一次 tick 继续。
//
// 来源：core/autonomous/host.ts
package autonomous

import (
	"context"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const DEFAULT_AUTONOMOUS_HOST_TICK_MS int64 = 20_000

// AutonomousGoalLock 是宿主需要的领导者锁形状；scheduled.SchedulerLock 已满足该接口。
type AutonomousGoalLock interface {
	IsHeld() bool
	TryAcquire(owner string) bool
	Heartbeat(owner string)
	Release()
}

// AutonomousHostPowerPolicy 是宿主电池策略。
type AutonomousHostPowerPolicy struct {
	PauseAutonomousGoals bool
	Level                *string
	Warning              *string
}

// AutonomousGoalHostOptions 是构造宿主的选项。
type AutonomousGoalHostOptions struct {
	Store    *AutonomousGoalStore
	RunGoal  func(context.Context, AutonomousHeartbeatContext) (AutonomousRunResult, error)
	Lock     AutonomousGoalLock
	Owner    string
	TickMs   *int64
	Now      func() int64
	TimeZone string
	// GetPowerPolicy 是电池策略来源；默认采样操作系统电源状态。
	GetPowerPolicy func() (AutonomousHostPowerPolicy, error)
	// OnPowerPaused 在策略开始暂停自主运行时调用。
	OnPowerPaused func(AutonomousHostPowerPolicy)
}

// AutonomousGoalHostTickResult 是宿主一次 tick 的结果。
type AutonomousGoalHostTickResult struct {
	NowMs         int64                          `json:"nowMs"`
	Skipped       *string                        `json:"skipped,omitempty"`
	PausedByPower bool                           `json:"pausedByPower"`
	Heartbeat     *AutonomousHeartbeatTickResult `json:"heartbeat,omitempty"`
}

func defaultPowerPolicy() AutonomousHostPowerPolicy {
	state := util.GetPowerState(util.PowerStateDeps{})
	policy := util.ResolvePowerPolicy(&state)
	out := AutonomousHostPowerPolicy{PauseAutonomousGoals: policy.PauseAutonomousGoals}
	level := string(policy.Level)
	out.Level = &level
	out.Warning = policy.Warning
	return out
}

// AutonomousGoalHost 是宿主侧自主目标运行器。
type AutonomousGoalHost struct {
	heartbeat      *AutonomousHeartbeatRunner
	lock           AutonomousGoalLock
	owner          string
	tickMs         int64
	now            func() int64
	getPowerPolicy func() (AutonomousHostPowerPolicy, error)
	onPowerPaused  func(AutonomousHostPowerPolicy)

	mu             sync.Mutex
	timer          *time.Timer
	stopCh         chan struct{}
	started        bool
	tickInProgress bool
	powerPaused    bool
}

// NewAutonomousGoalHost 构造宿主。
func NewAutonomousGoalHost(options AutonomousGoalHostOptions) *AutonomousGoalHost {
	now := options.Now
	if now == nil {
		now = nowMillis
	}
	tickMs := DEFAULT_AUTONOMOUS_HOST_TICK_MS
	if options.TickMs != nil && *options.TickMs > 0 {
		tickMs = *options.TickMs
	}
	getPower := options.GetPowerPolicy
	if getPower == nil {
		getPower = func() (AutonomousHostPowerPolicy, error) { return defaultPowerPolicy(), nil }
	}
	interval := tickMs
	host := &AutonomousGoalHost{
		heartbeat: NewAutonomousHeartbeatRunner(AutonomousHeartbeatRunnerOptions{
			Store:      options.Store,
			RunGoal:    options.RunGoal,
			Now:        options.Now,
			TimeZone:   options.TimeZone,
			IntervalMs: &interval,
		}),
		lock:           options.Lock,
		owner:          options.Owner,
		tickMs:         tickMs,
		now:            now,
		getPowerPolicy: getPower,
		onPowerPaused:  options.OnPowerPaused,
	}
	return host
}

// IsLeader 报告本宿主是否已启动且持有领导者锁。
func (h *AutonomousGoalHost) IsLeader() bool {
	h.mu.Lock()
	started := h.started
	h.mu.Unlock()
	return started && h.lock.IsHeld()
}

// Start 获取领导者锁并开始轮询。另一个进程持有锁时返回 false，
// 该宿主保持跟随者身份，不运行任何东西。
func (h *AutonomousGoalHost) Start() bool {
	h.mu.Lock()
	if h.started {
		h.mu.Unlock()
		return true
	}
	h.mu.Unlock()
	if !h.lock.TryAcquire(h.owner) {
		return false
	}
	h.mu.Lock()
	h.started = true
	stopCh := make(chan struct{})
	h.stopCh = stopCh
	timer := time.NewTimer(time.Duration(h.tickMs) * time.Millisecond)
	h.timer = timer
	h.mu.Unlock()

	h.heartbeat.Reset()
	h.heartbeat.RecoverOnStartup()

	go func() {
		for {
			select {
			case <-stopCh:
				return
			case <-timer.C:
				h.lock.Heartbeat(h.owner)
				_, _ = h.Tick()
				timer.Reset(time.Duration(h.tickMs) * time.Millisecond)
			}
		}
	}()
	// 第一次 tick 与间隔 tick 一样是尽力而为。
	go func() { _, _ = h.Tick() }()
	return true
}

// Stop 停止定时器并释放领导者锁。
func (h *AutonomousGoalHost) Stop() {
	h.mu.Lock()
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	if h.stopCh != nil {
		close(h.stopCh)
		h.stopCh = nil
	}
	wasStarted := h.started
	h.started = false
	h.mu.Unlock()
	h.heartbeat.Stop()
	if wasStarted {
		h.lock.Release()
	}
}

// Tick 执行一次受电池策略门控的到期检查。
func (h *AutonomousGoalHost) Tick(nowMs ...int64) (AutonomousGoalHostTickResult, error) {
	effectiveNow := h.now()
	if len(nowMs) > 0 {
		effectiveNow = nowMs[0]
	}
	if !h.IsLeader() {
		skipped := "not-leader"
		return AutonomousGoalHostTickResult{NowMs: effectiveNow, Skipped: &skipped, PausedByPower: false}, nil
	}
	h.mu.Lock()
	if h.tickInProgress {
		h.mu.Unlock()
		skipped := "already-running"
		return AutonomousGoalHostTickResult{NowMs: effectiveNow, Skipped: &skipped, PausedByPower: false}, nil
	}
	h.tickInProgress = true
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.tickInProgress = false
		h.mu.Unlock()
	}()

	policy, err := h.getPowerPolicy()
	if err != nil {
		policy = AutonomousHostPowerPolicy{PauseAutonomousGoals: false}
	}
	if policy.PauseAutonomousGoals {
		h.mu.Lock()
		already := h.powerPaused
		h.powerPaused = true
		h.mu.Unlock()
		if !already && h.onPowerPaused != nil {
			h.onPowerPaused(policy)
		}
		skipped := "paused-by-power"
		return AutonomousGoalHostTickResult{NowMs: effectiveNow, Skipped: &skipped, PausedByPower: true}, nil
	}
	h.mu.Lock()
	h.powerPaused = false
	h.mu.Unlock()
	heartbeat, hbErr := h.heartbeat.RunOnce(effectiveNow)
	if hbErr != nil {
		return AutonomousGoalHostTickResult{NowMs: effectiveNow, PausedByPower: false}, hbErr
	}
	if heartbeat.Skipped != nil && *heartbeat.Skipped == "stopped" {
		skipped := "stopped"
		return AutonomousGoalHostTickResult{
			NowMs:         effectiveNow,
			Skipped:       &skipped,
			PausedByPower: false,
			Heartbeat:     &heartbeat,
		}, nil
	}
	return AutonomousGoalHostTickResult{NowMs: effectiveNow, PausedByPower: false, Heartbeat: &heartbeat}, nil
}
