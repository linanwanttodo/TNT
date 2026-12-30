// TurnRunnerService 的排空、停止、去重与后台运行停止行为测试。
// 来源：extensions/cli/src/services/TurnRunnerService.test.ts
package services

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/stream"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

// 缩短间隔让空闲循环在测试之间快速退出。
var fastTurnRunnerOptions = TurnRunnerOptions{PollIntervalMs: 5, IdleTimeoutMs: 50}

var liveRunners []*TurnRunnerService

func createRunner() *TurnRunnerService {
	runner := NewTurnRunnerService(fastTurnRunnerOptions)
	liveRunners = append(liveRunners, runner)
	return runner
}

func waitForCondition(t *testing.T, timeout time.Duration, condition func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return condition()
}

func cleanupTurnRunners(t *testing.T) {
	t.Helper()
	stream.MessageQueueInstance.ClearMessages()
	subagent.ClearBackgroundSubagentRegistry()
	for _, runner := range liveRunners {
		if !waitForCondition(t, 2*time.Second, func() bool { return !runner.IsRunning() }) {
			t.Fatalf("runner still running after cleanup")
		}
	}
	liveRunners = nil
}

func TestTurnRunnerServiceDrainAndStop(t *testing.T) {
	t.Run("drains an enqueued message when the runner is idle", func(t *testing.T) {
		runner := createRunner()
		stream.MessageQueueInstance.EnqueueMessage("first prompt", nil, nil)

		var calls int32
		var gotMessage string
		var mu sync.Mutex
		runTurn := func(_ context.Context, message *stream.QueuedMessage) error {
			mu.Lock()
			gotMessage = message.Message
			mu.Unlock()
			atomic.AddInt32(&calls, 1)
			return nil
		}
		runner.StartDraining(context.Background(), runTurn)

		if !waitForCondition(t, 2*time.Second, func() bool { return atomic.LoadInt32(&calls) == 1 }) {
			t.Fatalf("runTurn not called once, got %d", atomic.LoadInt32(&calls))
		}
		mu.Lock()
		defer mu.Unlock()
		if gotMessage != "first prompt" {
			t.Fatalf("expected first prompt, got %q", gotMessage)
		}
		cleanupTurnRunners(t)
	})

	t.Run("keeps draining messages enqueued during a running turn", func(t *testing.T) {
		runner := createRunner()
		releaseFirst := make(chan struct{})
		var calls int32
		var secondMessage string
		var mu sync.Mutex
		runTurn := func(_ context.Context, message *stream.QueuedMessage) error {
			n := atomic.AddInt32(&calls, 1)
			if n == 1 {
				<-releaseFirst
			} else {
				mu.Lock()
				secondMessage = message.Message
				mu.Unlock()
			}
			return nil
		}

		stream.MessageQueueInstance.EnqueueMessage("first prompt", nil, nil)
		runner.StartDraining(context.Background(), runTurn)

		if !waitForCondition(t, 2*time.Second, func() bool { return atomic.LoadInt32(&calls) == 1 }) {
			t.Fatalf("first turn did not start")
		}
		stream.MessageQueueInstance.EnqueueMessage("second prompt", nil, nil)
		close(releaseFirst)

		if !waitForCondition(t, 2*time.Second, func() bool { return atomic.LoadInt32(&calls) == 2 }) {
			t.Fatalf("second turn did not start")
		}
		mu.Lock()
		got := secondMessage
		mu.Unlock()
		if got != "second prompt" {
			t.Fatalf("expected second prompt, got %q", got)
		}
		if !runner.IsRunning() {
			t.Fatalf("runner should still be running")
		}
		cleanupTurnRunners(t)
	})

	t.Run("requestStop aborts the running turn and the runner goes idle", func(t *testing.T) {
		runner := createRunner()
		var observedAborted int32
		runTurn := func(_ context.Context, _ *stream.QueuedMessage) error {
			select {
			case <-context.Background().Done():
				return nil
			default:
				return nil
			}
		}
		blockingTurn := func(ctx context.Context, _ *stream.QueuedMessage) error {
			<-ctx.Done()
			atomic.StoreInt32(&observedAborted, 1)
			return context.Canceled
		}
		_ = runTurn

		stream.MessageQueueInstance.EnqueueMessage("stoppable prompt", nil, nil)
		runner.StartDraining(context.Background(), blockingTurn)
		if !waitForCondition(t, 2*time.Second, func() bool { return runner.IsRunning() }) {
			t.Fatalf("runner did not start")
		}

		runner.RequestStop()

		if !waitForCondition(t, 2*time.Second, func() bool { return atomic.LoadInt32(&observedAborted) == 1 }) {
			t.Fatalf("turn not aborted")
		}
		if !waitForCondition(t, 2*time.Second, func() bool { return !runner.IsRunning() }) {
			t.Fatalf("runner still running")
		}
	})

	t.Run("requestStop is a no-op when no turn is running", func(t *testing.T) {
		runner := createRunner()
		runner.RequestStop()
		if runner.IsRunning() {
			t.Fatalf("runner should not be running")
		}
		cleanupTurnRunners(t)
	})

	t.Run("startDraining is idempotent while a loop is live", func(t *testing.T) {
		runner := createRunner()
		stream.MessageQueueInstance.EnqueueMessage("only prompt", nil, nil)
		var calls int32
		runTurn := func(_ context.Context, _ *stream.QueuedMessage) error {
			atomic.AddInt32(&calls, 1)
			return nil
		}

		runner.StartDraining(context.Background(), runTurn)
		runner.StartDraining(context.Background(), runTurn)
		runner.StartDraining(context.Background(), runTurn)

		if !waitForCondition(t, 2*time.Second, func() bool { return atomic.LoadInt32(&calls) == 1 }) {
			t.Fatalf("expected 1 call, got %d", atomic.LoadInt32(&calls))
		}
		if !runner.IsRunning() {
			t.Fatalf("runner should be running")
		}

		stream.MessageQueueInstance.EnqueueMessage("follow-up", nil, nil)
		if !waitForCondition(t, 2*time.Second, func() bool { return atomic.LoadInt32(&calls) == 2 }) {
			t.Fatalf("expected 2 calls, got %d", atomic.LoadInt32(&calls))
		}
		cleanupTurnRunners(t)
	})

	t.Run("requestStop notifies registered listeners and unsubscribing removes them", func(t *testing.T) {
		runner := createRunner()
		var listenerCalls int32
		unsubscribe := runner.OnStopRequest(func() { atomic.AddInt32(&listenerCalls, 1) })

		stream.MessageQueueInstance.EnqueueMessage("interruptible prompt", nil, nil)
		runner.StartDraining(context.Background(), func(ctx context.Context, _ *stream.QueuedMessage) error {
			<-ctx.Done()
			return context.Canceled
		})
		if !waitForCondition(t, 2*time.Second, func() bool { return runner.IsRunning() }) {
			t.Fatalf("runner did not start")
		}

		runner.RequestStop()

		if atomic.LoadInt32(&listenerCalls) != 1 {
			t.Fatalf("expected listener called once, got %d", atomic.LoadInt32(&listenerCalls))
		}
		if !waitForCondition(t, 2*time.Second, func() bool { return !runner.IsRunning() }) {
			t.Fatalf("runner still running")
		}

		unsubscribe()
		stream.MessageQueueInstance.EnqueueMessage("second prompt", nil, nil)
		runner.StartDraining(context.Background(), func(context.Context, *stream.QueuedMessage) error { return nil })
		if !waitForCondition(t, 2*time.Second, func() bool { return runner.IsRunning() }) {
			t.Fatalf("runner did not restart")
		}

		runner.RequestStop()
		if atomic.LoadInt32(&listenerCalls) != 1 {
			t.Fatalf("listener should not be called after unsubscribe, got %d", atomic.LoadInt32(&listenerCalls))
		}
		cleanupTurnRunners(t)
	})

	t.Run("requestStop drops queued messages so no new turn starts after a stop", func(t *testing.T) {
		runner := createRunner()
		var mu sync.Mutex
		var ran []string
		stream.MessageQueueInstance.EnqueueMessage("first prompt", nil, nil)
		runner.StartDraining(context.Background(), func(ctx context.Context, message *stream.QueuedMessage) error {
			mu.Lock()
			ran = append(ran, message.Message)
			mu.Unlock()
			<-ctx.Done()
			mu.Lock()
			ran = append(ran, "first-aborted")
			mu.Unlock()
			return context.Canceled
		})
		if !waitForCondition(t, 2*time.Second, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(ran) == 1
		}) {
			t.Fatalf("first turn did not start")
		}
		stream.MessageQueueInstance.EnqueueMessage("second queued", nil, nil)

		runner.RequestStop()

		if !waitForCondition(t, 2*time.Second, func() bool { return !runner.IsRunning() }) {
			t.Fatalf("runner still running")
		}
		mu.Lock()
		defer mu.Unlock()
		if len(ran) != 2 || ran[0] != "first prompt" || ran[1] != "first-aborted" {
			t.Fatalf("unexpected turn log: %v", ran)
		}
	})

	t.Run("requestStop stops the session's background runs, even with no turn running", func(t *testing.T) {
		runner := createRunner()
		var stopMine, stopTheirs int32
		subagent.RegisterBackgroundSubagentRun("run-1", "session-1", func() bool {
			atomic.AddInt32(&stopMine, 1)
			return true
		})
		subagent.RegisterBackgroundSubagentRun("run-2", "session-2", func() bool {
			atomic.AddInt32(&stopTheirs, 1)
			return true
		})

		// 没有进行中的轮次：这是跨轮次的情形，运行是几轮前派发的，只有登记处还记得。
		runner.RequestStop("session-1")

		if atomic.LoadInt32(&stopMine) != 1 {
			t.Fatalf("expected session-1 stop once, got %d", atomic.LoadInt32(&stopMine))
		}
		if atomic.LoadInt32(&stopTheirs) != 0 {
			t.Fatalf("session-2 stop should not be called")
		}
		if subagent.BackgroundSubagentRunCount("session-2") != 1 {
			t.Fatalf("session-2 run should remain registered")
		}

		runner.RequestStop()
		if atomic.LoadInt32(&stopTheirs) != 1 {
			t.Fatalf("expected session-2 stop once, got %d", atomic.LoadInt32(&stopTheirs))
		}
		if subagent.BackgroundSubagentRunCount() != 0 {
			t.Fatalf("all runs should be cleared")
		}
		cleanupTurnRunners(t)
	})
}
