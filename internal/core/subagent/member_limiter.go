// 子 agent 派发的有界并发。
// 两个上限共用一个 FIFO 信号量实现：
//   - 团队成员限制器，防止 lead 把大名册一次性展开成无界并行；
//   - 全局子 agent 限制器，约束进程内最外层派发（普通与工作流）。
//
// 嵌套派发不占全局名额（见 dispatchScope.go 的 AcquireGlobalSlotForDispatch），
// 所以持有全局名额的团队 lead 总能派发成员而不会与自己死锁。
//
// 等待是 FIFO 的：名额全满时后来者排队而不是被丢弃，释放时直接把名额转给下一个等待者，
// 计数不会在释放与唤醒之间超限。排队派发接受取消信号，取消后离开队列而不占名额。
//
// 来源：core/subagent/memberLimiter.ts
package subagent

import (
	"context"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
)

const MAX_CONCURRENT_TEAM_MEMBERS = 8

// DEFAULT_SUBAGENT_CONCURRENCY 是进程内最外层派发的默认上限。
const DEFAULT_SUBAGENT_CONCURRENCY = 8

// ResolveSubagentConcurrencyLimit 解析 TNT_SUBAGENT_CONCURRENCY；
// 任何非正整数（未设置、空白、非数字、小数、0、负数）都回退默认值。
func ResolveSubagentConcurrencyLimit(raw *string) int {
	value := ""
	if raw != nil {
		value = *raw
	} else {
		value = os.Getenv("TNT_SUBAGENT_CONCURRENCY")
	}
	if strings.TrimSpace(value) == "" {
		return DEFAULT_SUBAGENT_CONCURRENCY
	}
	parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || math.Trunc(parsed) != parsed || parsed <= 0 {
		return DEFAULT_SUBAGENT_CONCURRENCY
	}
	return int(parsed)
}

type semWaiter struct {
	ready chan struct{}
}

// ConcurrencySemaphore 是 FIFO 计数信号量。
type ConcurrencySemaphore struct {
	mu         sync.Mutex
	baseLimit  int
	dynamicCap *int
	active     int
	waiters    []*semWaiter
	label      string
}

// NewConcurrencySemaphore 构造信号量；label 用于取消消息。
func NewConcurrencySemaphore(limit int, label string) *ConcurrencySemaphore {
	if limit < 1 {
		limit = 1
	}
	return &ConcurrencySemaphore{baseLimit: limit, label: label}
}

// Active 返回当前占用的名额数。
func (s *ConcurrencySemaphore) Active() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}

// Queued 返回排队等待的调用数。
func (s *ConcurrencySemaphore) Queued() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.waiters)
}

// Capacity 返回应用动态上限后的有效上限。
func (s *ConcurrencySemaphore) Capacity() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.limitLocked()
}

// BaseCapacity 返回未应用动态上限的配置上限。
func (s *ConcurrencySemaphore) BaseCapacity() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.baseLimit
}

func (s *ConcurrencySemaphore) limitLocked() int {
	if s.dynamicCap == nil {
		return s.baseLimit
	}
	if *s.dynamicCap < s.baseLimit {
		return *s.dynamicCap
	}
	return s.baseLimit
}

func (s *ConcurrencySemaphore) cancelledError() error {
	return fmt.Errorf("cancelled by the user while waiting for a %s slot", s.label)
}

// Acquire 获取一个名额；排队时被取消则返回取消错误且不占名额。
func (s *ConcurrencySemaphore) Acquire(ctx context.Context) error {
	if ctx != nil && ctx.Err() != nil {
		return s.cancelledError()
	}
	s.mu.Lock()
	if s.active < s.limitLocked() {
		s.active++
		s.mu.Unlock()
		return nil
	}
	waiter := &semWaiter{ready: make(chan struct{})}
	s.waiters = append(s.waiters, waiter)
	s.mu.Unlock()
	if ctx == nil {
		<-waiter.ready
		return nil
	}
	select {
	case <-waiter.ready:
		return nil
	case <-ctx.Done():
		s.mu.Lock()
		index := -1
		for i, candidate := range s.waiters {
			if candidate == waiter {
				index = i
				break
			}
		}
		if index >= 0 {
			s.waiters = append(s.waiters[:index], s.waiters[index+1:]...)
			s.mu.Unlock()
			return s.cancelledError()
		}
		s.mu.Unlock()
		// 已经被唤醒拿到名额：归还名额再报取消，避免名额泄漏。
		<-waiter.ready
		s.Release()
		return s.cancelledError()
	}
}

// Release 归还一个名额并唤醒 FIFO 等待者。
func (s *ConcurrencySemaphore) Release() {
	s.mu.Lock()
	if s.active > 0 {
		s.active--
	}
	s.wakeWaitersLocked()
	s.mu.Unlock()
}

func (s *ConcurrencySemaphore) wakeWaitersLocked() {
	for s.active < s.limitLocked() && len(s.waiters) > 0 {
		next := s.waiters[0]
		s.waiters = s.waiters[1:]
		// 先为被唤醒者预留名额再唤醒，避免并发 acquire 抢走同一份余量。
		s.active++
		close(next.ready)
	}
}

// SetDynamicCap 在基础上限上叠加临时上限；nil 移除并恢复基础上限。活动名额不被打断。
func (s *ConcurrencySemaphore) SetDynamicCap(cap *int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var normalized *int
	if cap != nil {
		value := *cap
		if value < 1 {
			value = 1
		}
		normalized = &value
	}
	if normalized != nil && s.dynamicCap != nil && *normalized == *s.dynamicCap {
		return
	}
	if normalized == nil && s.dynamicCap == nil {
		return
	}
	s.dynamicCap = normalized
	s.wakeWaitersLocked()
}

// WithSlot 在名额内执行 task。
func (s *ConcurrencySemaphore) WithSlot(ctx context.Context, task func() error) error {
	if err := s.Acquire(ctx); err != nil {
		return err
	}
	defer s.Release()
	return task()
}

// Reset 是测试缝：重置为干净状态（假设没有排队的等待者）。
func (s *ConcurrencySemaphore) Reset(nextLimit ...int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	limit := s.baseLimit
	if len(nextLimit) > 0 {
		limit = nextLimit[0]
	}
	if limit < 1 {
		limit = 1
	}
	s.baseLimit = limit
	s.dynamicCap = nil
	s.active = 0
	s.waiters = nil
}

var (
	teamMemberSemaphore     = NewConcurrencySemaphore(MAX_CONCURRENT_TEAM_MEMBERS, "member")
	globalSubagentSemaphore = NewConcurrencySemaphore(ResolveSubagentConcurrencyLimit(nil), "subagent")
)

// GetActiveTeamMemberCount 返回活动成员名额数。
func GetActiveTeamMemberCount() int { return teamMemberSemaphore.Active() }

// GetTeamMemberConcurrencyLimit 返回电池策略生效后的成员上限。
func GetTeamMemberConcurrencyLimit() int { return teamMemberSemaphore.Capacity() }

// GetTeamMemberBaseConcurrencyLimit 返回电池策略前的配置成员上限。
func GetTeamMemberBaseConcurrencyLimit() int { return teamMemberSemaphore.BaseCapacity() }

// SetTeamMemberConcurrencyCap 应用临时成员上限；nil 恢复配置上限。
func SetTeamMemberConcurrencyCap(cap *int) { teamMemberSemaphore.SetDynamicCap(cap) }

// AcquireTeamMemberSlot 获取一个团队成员名额。
func AcquireTeamMemberSlot(ctx context.Context) error { return teamMemberSemaphore.Acquire(ctx) }

// ReleaseTeamMemberSlot 归还一个团队成员名额。
func ReleaseTeamMemberSlot() { teamMemberSemaphore.Release() }

// WithTeamMemberSlot 在成员名额内执行 task。
func WithTeamMemberSlot(ctx context.Context, task func() error) error {
	return teamMemberSemaphore.WithSlot(ctx, task)
}

// ResetTeamMemberLimiter 是测试缝：重置进程级成员限制器。
func ResetTeamMemberLimiter(nextLimit ...int) {
	if len(nextLimit) > 0 {
		teamMemberSemaphore.Reset(nextLimit[0])
		return
	}
	teamMemberSemaphore.Reset(MAX_CONCURRENT_TEAM_MEMBERS)
}

// GetActiveSubagentCount 返回当前持有全局名额的最外层派发数。
func GetActiveSubagentCount() int { return globalSubagentSemaphore.Active() }

// GetQueuedSubagentCount 返回排队等待全局名额的最外层派发数。
func GetQueuedSubagentCount() int { return globalSubagentSemaphore.Queued() }

// GetSubagentConcurrencyLimit 返回当前生效的全局上限。
func GetSubagentConcurrencyLimit() int { return globalSubagentSemaphore.Capacity() }

// GetSubagentBaseConcurrencyLimit 返回电池策略前的配置全局上限。
func GetSubagentBaseConcurrencyLimit() int { return globalSubagentSemaphore.BaseCapacity() }

// SetSubagentConcurrencyCap 应用临时全局上限；nil 恢复配置上限。
func SetSubagentConcurrencyCap(cap *int) { globalSubagentSemaphore.SetDynamicCap(cap) }

// AcquireSubagentSlot 获取一个全局子 agent 名额。
func AcquireSubagentSlot(ctx context.Context) error { return globalSubagentSemaphore.Acquire(ctx) }

// ReleaseSubagentSlot 归还一个全局子 agent 名额。
func ReleaseSubagentSlot() { globalSubagentSemaphore.Release() }

// WithSubagentSlot 在全局名额内执行 task。
func WithSubagentSlot(ctx context.Context, task func() error) error {
	return globalSubagentSemaphore.WithSlot(ctx, task)
}

// ResetSubagentLimiter 是测试缝：重置全局限制器；未显式给值时重读环境变量。
func ResetSubagentLimiter(nextLimit ...int) {
	if len(nextLimit) > 0 {
		globalSubagentSemaphore.Reset(nextLimit[0])
		return
	}
	globalSubagentSemaphore.Reset(ResolveSubagentConcurrencyLimit(nil))
}
