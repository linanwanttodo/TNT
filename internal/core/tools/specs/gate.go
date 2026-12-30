// 执行闸门：按槽串行化工具执行，但等待永远不会无限阻塞。
// 来源：core/tools/specs/gate.ts
package specs

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// BarrierOutcome 说明一个槽为何被释放。
type BarrierOutcome = string

const (
	BarrierOutcomeCompleted BarrierOutcome = "completed"
	BarrierOutcomeTimeout   BarrierOutcome = "timeout"
	BarrierOutcomeAborted   BarrierOutcome = "aborted"
)

// BarrierRecord 是一次屏障等待的结果记录。
type BarrierRecord struct {
	Key      string
	Outcome  BarrierOutcome
	WaitedMs int64
}

// BarrierObserver 接收屏障记录。
type BarrierObserver func(record BarrierRecord)

// DefaultWriteBarrierTimeoutMs 是默认的屏障等待超时（毫秒）。
const DefaultWriteBarrierTimeoutMs = 2_000

// ExecutionGate 串行化工具执行而不永久阻塞。
// 每个槽是一条 promise 链：调用方等待前一位持有者，再延长链。
// 等待有上限：超时的调用方不再等、直接执行，保持队列顺序同时避免硬互斥导致的卡死。
type ExecutionGate struct {
	mu               sync.Mutex
	chains           map[string]chan struct{}
	observers        map[int]BarrierObserver
	nextObserverID   int
	barrierTimeoutMs int64
}

// NewExecutionGate 创建执行闸门；timeoutMs <= 0 时使用默认 2 秒。
func NewExecutionGate(barrierTimeoutMs int64) *ExecutionGate {
	if barrierTimeoutMs <= 0 {
		barrierTimeoutMs = DefaultWriteBarrierTimeoutMs
	}
	return &ExecutionGate{
		chains:           map[string]chan struct{}{},
		observers:        map[int]BarrierObserver{},
		barrierTimeoutMs: barrierTimeoutMs,
	}
}

// OnBarrier 注册屏障观察者，返回取消注册的函数。
func (g *ExecutionGate) OnBarrier(observer BarrierObserver) func() {
	g.mu.Lock()
	defer g.mu.Unlock()
	id := g.nextObserverID
	g.nextObserverID++
	g.observers[id] = observer
	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		delete(g.observers, id)
	}
}

// Run 在持有 keys 全部槽的情况下执行 task。
// 键按排序顺序获取，声称重叠集合的两个调用方不会死锁。
func (g *ExecutionGate) Run(keys []string, task func() error, signal context.Context) error {
	ordered := uniqueSorted(keys)
	if len(ordered) == 0 {
		return task()
	}

	releases := make([]func(), 0, len(ordered))
	for _, key := range ordered {
		release, err := g.acquire(key, g.barrierTimeoutMs, signal)
		if err != nil {
			for i := len(releases) - 1; i >= 0; i-- {
				releases[i]()
			}
			return err
		}
		releases = append(releases, release)
	}

	taskErr := task()
	for i := len(releases) - 1; i >= 0; i-- {
		releases[i]()
	}
	return taskErr
}

func uniqueSorted(keys []string) []string {
	seen := make(map[string]struct{}, len(keys))
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func (g *ExecutionGate) acquire(key string, timeoutMs int64, signal context.Context) (func(), error) {
	started := time.Now()
	g.mu.Lock()
	predecessor := g.chains[key]
	// 先延长链再等待，让后面的调用方排在我们的释放上，而不是我们仍在等待的前任上。
	held := make(chan struct{})
	g.chains[key] = held
	g.mu.Unlock()

	var releaseOnce sync.Once
	finish := func() {
		releaseOnce.Do(func() {
			close(held)
			g.mu.Lock()
			if g.chains[key] == held {
				delete(g.chains, key)
			}
			g.mu.Unlock()
		})
	}

	if predecessor == nil {
		return finish, nil
	}

	outcome := raceBarrier(predecessor, timeoutMs, signal)
	if outcome != BarrierOutcomeCompleted {
		waited := time.Since(started).Milliseconds()
		g.emit(BarrierRecord{Key: key, Outcome: outcome, WaitedMs: waited})
		util.SessionLog.Debug("Barrier wait cut short; proceeding anyway", map[string]any{
			"key":      key,
			"outcome":  outcome,
			"waitedMs": waited,
		})
	}
	return finish, nil
}

func (g *ExecutionGate) emit(record BarrierRecord) {
	g.mu.Lock()
	observers := make([]BarrierObserver, 0, len(g.observers))
	for _, observer := range g.observers {
		observers = append(observers, observer)
	}
	g.mu.Unlock()
	for _, observer := range observers {
		func(observer BarrierObserver) {
			defer func() {
				if recovered := recover(); recovered != nil {
					util.SessionLog.Debug("Barrier observer threw", map[string]any{"error": recovered})
				}
			}()
			observer(record)
		}(observer)
	}
}

func raceBarrier(predecessor chan struct{}, timeoutMs int64, signal context.Context) BarrierOutcome {
	timer := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
	defer timer.Stop()

	var aborted <-chan struct{}
	if signal != nil {
		if signal.Err() != nil {
			return BarrierOutcomeAborted
		}
		aborted = signal.Done()
	}

	select {
	case <-predecessor:
		return BarrierOutcomeCompleted
	case <-timer.C:
		return BarrierOutcomeTimeout
	case <-aborted:
		return BarrierOutcomeAborted
	}
}
