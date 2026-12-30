// 进程级的轮次仲裁：任何表面（TUI、serve）把消息排进 messageQueue 后调用
// StartDraining，只有一条排空循环消费队列，两个表面不会同时驱动引擎。
// 循环在队列触发 messageQueued 时被唤醒，并退化为轮询；空闲一段时间后退出。
//
// 来源：extensions/cli/src/services/TurnRunnerService.ts
package services

import (
	"context"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/stream"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// RunTurn 执行一条排队消息的一个轮次；ctx 被取消即用户要求中止。
type RunTurn func(ctx context.Context, message *stream.QueuedMessage) error

// TurnRunnerOptions 是轮询与空闲超时设置。
type TurnRunnerOptions struct {
	PollIntervalMs int
	IdleTimeoutMs  int
}

var defaultTurnRunnerOptions = TurnRunnerOptions{
	PollIntervalMs: 150,
	IdleTimeoutMs:  10_000,
}

// TurnRunnerService 仲裁谁在运行 agent 轮次循环。
type TurnRunnerService struct {
	mu            sync.Mutex
	options       TurnRunnerOptions
	draining      bool
	currentCancel context.CancelFunc
	stopListeners map[uint64]func()
	nextListener  uint64
	defaultRun    RunTurn
}

// NewTurnRunnerService 创建服务；options 为空时使用默认轮询/空闲参数。
func NewTurnRunnerService(options ...TurnRunnerOptions) *TurnRunnerService {
	opts := defaultTurnRunnerOptions
	if len(options) > 0 {
		if options[0].PollIntervalMs > 0 {
			opts.PollIntervalMs = options[0].PollIntervalMs
		}
		if options[0].IdleTimeoutMs > 0 {
			opts.IdleTimeoutMs = options[0].IdleTimeoutMs
		}
	}
	return &TurnRunnerService{
		options:       opts,
		stopListeners: map[uint64]func(){},
	}
}

// SetDefaultRunTurn 注册跨单次排空请求存活的轮次管线；
// TUI 挂载时设置一次，使其它表面在引擎空闲时排入的消息也能启动循环。
func (s *TurnRunnerService) SetDefaultRunTurn(runTurn RunTurn) {
	s.mu.Lock()
	s.defaultRun = runTurn
	s.mu.Unlock()
}

// StartDraining 启动排空循环；已有循环运行时幂等返回。
// runTurn 为空时使用默认管线，二者都没有则不做任何事。
func (s *TurnRunnerService) StartDraining(ctx context.Context, runTurn RunTurn) {
	s.mu.Lock()
	if s.draining {
		s.mu.Unlock()
		util.SessionLog.Debug("TurnRunner: drain loop already running", nil)
		return
	}
	pipeline := runTurn
	if pipeline == nil {
		pipeline = s.defaultRun
	}
	if pipeline == nil {
		s.mu.Unlock()
		return
	}
	s.draining = true
	s.mu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}
	go s.drainLoop(ctx, pipeline)
}

// OnStopRequest 注册停止请求回调（给中断入口在本控制器之外的表面），
// 返回取消订阅函数。
func (s *TurnRunnerService) OnStopRequest(listener func()) func() {
	s.mu.Lock()
	s.nextListener++
	id := s.nextListener
	s.stopListeners[id] = listener
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		delete(s.stopListeners, id)
		s.mu.Unlock()
	}
}

// RequestStop 中止进行中的轮次、清空排队消息、停止该会话的后台子代理运行，
// 并通知停止监听者。清空队列很必要：否则排空循环会立刻用新控制器取下一条，
// 用户刚停下就又起一轮。后台运行按父会话登记，因此能停止更早轮次派发的运行；
// 不传会话时停止所有已登记运行（单会话进程的情况）。
func (s *TurnRunnerService) RequestStop(sessionID ...string) {
	stream.MessageQueueInstance.ClearMessages()
	s.mu.Lock()
	cancel := s.currentCancel
	listeners := make([]func(), 0, len(s.stopListeners))
	for _, listener := range s.stopListeners {
		listeners = append(listeners, listener)
	}
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	subagent.StopAllBackgroundSubagents(sessionID...)
	for _, listener := range listeners {
		if listener != nil {
			listener()
		}
	}
}

// IsRunning 报告排空循环是否在运行。
func (s *TurnRunnerService) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.draining
}

func (s *TurnRunnerService) drainLoop(ctx context.Context, runTurn RunTurn) {
	defer func() {
		s.mu.Lock()
		s.draining = false
		s.currentCancel = nil
		s.mu.Unlock()
	}()

	for {
		s.mu.Lock()
		running := s.draining
		s.mu.Unlock()
		if !running {
			return
		}
		message := s.waitForMessage(ctx)
		if message == nil {
			return
		}

		turnCtx, cancel := context.WithCancel(ctx)
		s.mu.Lock()
		s.currentCancel = cancel
		s.mu.Unlock()
		err := runTurn(turnCtx, message)
		cancel()
		// 中止是停止信号到达进行中的轮次，不是失败；其余错误记录后继续队列。
		if err != nil && turnCtx.Err() == nil {
			util.SessionLog.Error("TurnRunner: runTurn failed", map[string]any{"error": err})
		}
		s.mu.Lock()
		s.currentCancel = nil
		s.mu.Unlock()
	}
}

func (s *TurnRunnerService) waitForMessage(ctx context.Context) *stream.QueuedMessage {
	if immediate := stream.MessageQueueInstance.GetNextMessage(); immediate != nil {
		return immediate
	}

	resultCh := make(chan *stream.QueuedMessage, 1)
	var once sync.Once
	settle := func(message *stream.QueuedMessage) {
		once.Do(func() {
			resultCh <- message
		})
	}

	unsub := stream.MessageQueueInstance.On("messageQueued", func(_ any) {
		if next := stream.MessageQueueInstance.GetNextMessage(); next != nil {
			settle(next)
		}
	})
	defer unsub()

	pollTicker := time.NewTicker(time.Duration(s.options.PollIntervalMs) * time.Millisecond)
	defer pollTicker.Stop()
	idleTimer := time.NewTimer(time.Duration(s.options.IdleTimeoutMs) * time.Millisecond)
	defer idleTimer.Stop()

	for {
		select {
		case next := <-resultCh:
			return next
		case <-pollTicker.C:
			if next := stream.MessageQueueInstance.GetNextMessage(); next != nil {
				return next
			}
		case <-idleTimer.C:
			return nil
		case <-ctx.Done():
			return nil
		}
	}
}

// TurnRunnerInstance 是进程级的轮次仲裁单例（TS 的 turnRunnerService）。
var TurnRunnerInstance = NewTurnRunnerService()
