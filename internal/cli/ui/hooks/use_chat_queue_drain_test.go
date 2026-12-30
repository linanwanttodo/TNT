// 队列排空接缝测试：runOneTurn 把排空循环取出的消息交给处理函数、
// 透传图片映射、同一时刻只有一个排空循环、进入前已停止的消息跳过、
// 其它表面的停止请求转发给中断处理函数。
//
// 来源：extensions/cli/src/ui/hooks/useChat.queueDrain.test.ts
package hooks

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	clistream "github.com/linanwanttodo/TNT/internal/cli/stream"
)

func fastRunnerOptions() services.TurnRunnerOptions {
	return services.TurnRunnerOptions{PollIntervalMs: 5, IdleTimeoutMs: 50}
}

func waitUntil(t *testing.T, description string, probe func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if probe() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", description)
}

func TestRunOneTurnProcessesQueuedMessage(t *testing.T) {
	clistream.MessageQueueInstance.ClearMessages()
	runner := services.NewTurnRunnerService(fastRunnerOptions())
	defer waitRunnerIdle(t, runner)

	var mu sync.Mutex
	var received []string
	clistream.MessageQueueInstance.EnqueueMessage("follow-up prompt", nil, nil)
	runner.StartDraining(context.Background(), func(ctx context.Context, queued *clistream.QueuedMessage) error {
		RunOneTurn(ctx, queued, func(message string, imageMap map[string][]byte) {
			mu.Lock()
			received = append(received, message)
			mu.Unlock()
		})
		return nil
	})

	waitUntil(t, "queued message processed", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(received) == 1
	})
	mu.Lock()
	defer mu.Unlock()
	if received[0] != "follow-up prompt" {
		t.Fatalf("unexpected message: %q", received[0])
	}
}

func TestRunOneTurnPassesQueuedImageMap(t *testing.T) {
	clistream.MessageQueueInstance.ClearMessages()
	runner := services.NewTurnRunnerService(fastRunnerOptions())
	defer waitRunnerIdle(t, runner)

	imageMap := map[string][]byte{"img": []byte("png")}
	var mu sync.Mutex
	var got map[string][]byte
	clistream.MessageQueueInstance.EnqueueMessage("with image", imageMap, nil)
	runner.StartDraining(context.Background(), func(ctx context.Context, queued *clistream.QueuedMessage) error {
		RunOneTurn(ctx, queued, func(message string, images map[string][]byte) {
			mu.Lock()
			got = images
			mu.Unlock()
		})
		return nil
	})

	waitUntil(t, "queued image processed", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return got != nil
	})
	mu.Lock()
	defer mu.Unlock()
	if string(got["img"]) != "png" {
		t.Fatalf("unexpected image map: %+v", got)
	}
}

func TestRunOneTurnStartsOnlyOneDrainLoop(t *testing.T) {
	clistream.MessageQueueInstance.ClearMessages()
	runner := services.NewTurnRunnerService(fastRunnerOptions())
	defer waitRunnerIdle(t, runner)

	var mu sync.Mutex
	var first []string
	lateCalled := 0
	clistream.MessageQueueInstance.EnqueueMessage("first prompt", nil, nil)

	runner.StartDraining(context.Background(), func(ctx context.Context, queued *clistream.QueuedMessage) error {
		RunOneTurn(ctx, queued, func(message string, imageMap map[string][]byte) {
			mu.Lock()
			first = append(first, message)
			mu.Unlock()
		})
		return nil
	})
	runner.StartDraining(context.Background(), func(ctx context.Context, queued *clistream.QueuedMessage) error {
		mu.Lock()
		lateCalled++
		mu.Unlock()
		return nil
	})

	waitUntil(t, "first processed", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(first) == 1
	})
	if lateCalled != 0 {
		t.Fatalf("expected second drain loop not run")
	}

	clistream.MessageQueueInstance.EnqueueMessage("second prompt", nil, nil)
	waitUntil(t, "second processed", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(first) == 2
	})
	mu.Lock()
	defer mu.Unlock()
	if lateCalled != 0 {
		t.Fatalf("expected late loop never called")
	}
	if first[0] != "first prompt" || first[1] != "second prompt" {
		t.Fatalf("unexpected order: %v", first)
	}
}

func TestRunOneTurnSkipsStoppedQueuedMessage(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := 0
	queued := &clistream.QueuedMessage{
		ID:        "queued-1",
		Message:   "doomed prompt",
		Timestamp: time.Now().UnixMilli(),
	}
	RunOneTurn(ctx, queued, func(message string, imageMap map[string][]byte) {
		called++
	})
	if called != 0 {
		t.Fatalf("expected no processing for aborted signal, got %d", called)
	}
}

func TestRegisterStopRequestListenerRoutesToInterruptHandler(t *testing.T) {
	interruptCalls := 0
	unsubscribe := RegisterStopRequestListener(func() func() {
		return func() { interruptCalls++ }
	})
	services.TurnRunnerInstance.RequestStop()
	if interruptCalls != 1 {
		t.Fatalf("expected interrupt once, got %d", interruptCalls)
	}
	unsubscribe()
	services.TurnRunnerInstance.RequestStop()
	if interruptCalls != 1 {
		t.Fatalf("expected no interrupt after unsubscribe, got %d", interruptCalls)
	}
}

func waitRunnerIdle(t *testing.T, runner *services.TurnRunnerService) {
	t.Helper()
	clistream.MessageQueueInstance.ClearMessages()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !runner.IsRunning() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("runner still running")
}
