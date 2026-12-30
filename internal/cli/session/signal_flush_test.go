// 会话延迟状态信号处理的 parity 测试。
// 来源：extensions/cli/src/session/signalFlush.test.ts
package session

import (
	"reflect"
	"sync"
	"testing"
	"time"

	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

// fakeSignalTarget 模拟 Node 的 EventEmitter 信号面。
type fakeSignalTarget struct {
	mu       sync.Mutex
	handlers map[coresession.FlushSignal][]func()
}

func newFakeSignalTarget() *fakeSignalTarget {
	return &fakeSignalTarget{handlers: map[coresession.FlushSignal][]func(){}}
}

func (t *fakeSignalTarget) On(signal coresession.FlushSignal, listener func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.handlers[signal] = append(t.handlers[signal], listener)
}

func (t *fakeSignalTarget) RemoveListener(signal coresession.FlushSignal, listener func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	items := t.handlers[signal]
	wanted := reflect.ValueOf(listener).Pointer()
	for index, candidate := range items {
		if reflect.ValueOf(candidate).Pointer() == wanted {
			t.handlers[signal] = append(items[:index:index], items[index+1:]...)
			return
		}
	}
}

func (t *fakeSignalTarget) RemoveAllListeners(signal coresession.FlushSignal) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.handlers[signal] = nil
}

func (t *fakeSignalTarget) ListenerCount(signal coresession.FlushSignal) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.handlers[signal])
}

func (t *fakeSignalTarget) emit(signal coresession.FlushSignal) {
	t.mu.Lock()
	listeners := append([]func(){}, t.handlers[signal]...)
	t.mu.Unlock()
	for _, listener := range listeners {
		listener()
	}
}

type signalFlushSetup struct {
	target     *fakeSignalTarget
	flushCalls int
	releaseCnt int
	killCalls  []coresession.FlushSignal
	uninstall  func()
	mu         sync.Mutex
}

func setupSignalFlush(graceMs int) *signalFlushSetup {
	target := newFakeSignalTarget()
	setup := &signalFlushSetup{target: target}
	setup.uninstall = coresession.InstallSignalFlush(coresession.SignalFlushOptions{
		Flush: func() {
			setup.mu.Lock()
			setup.flushCalls++
			setup.mu.Unlock()
		},
		Release: func() {
			setup.mu.Lock()
			setup.releaseCnt++
			setup.mu.Unlock()
		},
		KillSelf: func(signal coresession.FlushSignal) {
			setup.mu.Lock()
			setup.killCalls = append(setup.killCalls, signal)
			setup.mu.Unlock()
		},
		SigtermGraceMs: graceMs,
		Target:         target,
	})
	return setup
}

func TestInstallSignalFlush(t *testing.T) {
	t.Run("SIGTERM as sole listener flushes, releases, and re-raises at once", func(t *testing.T) {
		setup := setupSignalFlush(1_000)
		setup.target.emit(coresession.SignalTerm)
		if setup.releaseCnt != 1 {
			t.Fatalf("release = %d, want 1", setup.releaseCnt)
		}
		if len(setup.killCalls) != 1 || setup.killCalls[0] != coresession.SignalTerm {
			t.Fatalf("killSelf = %v, want [SIGTERM]", setup.killCalls)
		}
		if got := setup.target.ListenerCount(coresession.SignalTerm); got != 0 {
			t.Fatalf("listener count = %d, want 0", got)
		}
	})

	t.Run("SIGTERM is not swallowed by a cleanup-only handler", func(t *testing.T) {
		setup := setupSignalFlush(30)
		var cleanupCalls int
		setup.target.On(coresession.SignalTerm, func() { cleanupCalls++ })

		setup.target.emit(coresession.SignalTerm)
		if setup.releaseCnt != 1 || cleanupCalls != 1 || len(setup.killCalls) != 0 {
			t.Fatalf("release=%d cleanup=%d kill=%v", setup.releaseCnt, cleanupCalls, setup.killCalls)
		}

		deadline := time.Now().Add(2 * time.Second)
		for len(setup.killCalls) == 0 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if len(setup.killCalls) != 1 || setup.killCalls[0] != coresession.SignalTerm {
			t.Fatalf("killSelf = %v, want [SIGTERM]", setup.killCalls)
		}
		if got := setup.target.ListenerCount(coresession.SignalTerm); got != 0 {
			t.Fatalf("listener count = %d, want 0", got)
		}
	})

	t.Run("a second SIGTERM during the grace period escalates immediately", func(t *testing.T) {
		setup := setupSignalFlush(10_000)
		setup.target.On(coresession.SignalTerm, func() {})
		setup.target.emit(coresession.SignalTerm)
		if len(setup.killCalls) != 0 {
			t.Fatalf("killSelf = %v, want none yet", setup.killCalls)
		}
		setup.target.emit(coresession.SignalTerm)
		if len(setup.killCalls) != 1 || setup.killCalls[0] != coresession.SignalTerm {
			t.Fatalf("killSelf = %v, want [SIGTERM]", setup.killCalls)
		}
		if got := setup.target.ListenerCount(coresession.SignalTerm); got != 0 {
			t.Fatalf("listener count = %d, want 0", got)
		}
	})

	t.Run("SIGINT with another handler flushes but keeps leases and stays armed", func(t *testing.T) {
		setup := setupSignalFlush(1_000)
		setup.target.On(coresession.SignalInt, func() {})
		setup.target.emit(coresession.SignalInt)
		setup.target.emit(coresession.SignalInt)
		if setup.flushCalls != 2 {
			t.Fatalf("flush = %d, want 2", setup.flushCalls)
		}
		if setup.releaseCnt != 0 {
			t.Fatalf("release = %d, want 0", setup.releaseCnt)
		}
		if len(setup.killCalls) != 0 {
			t.Fatalf("killSelf = %v, want none", setup.killCalls)
		}
		if got := setup.target.ListenerCount(coresession.SignalInt); got != 2 {
			t.Fatalf("listener count = %d, want 2", got)
		}
	})

	t.Run("SIGINT as sole listener releases and re-raises", func(t *testing.T) {
		setup := setupSignalFlush(1_000)
		setup.target.emit(coresession.SignalInt)
		if setup.releaseCnt != 1 {
			t.Fatalf("release = %d, want 1", setup.releaseCnt)
		}
		if len(setup.killCalls) != 1 || setup.killCalls[0] != coresession.SignalInt {
			t.Fatalf("killSelf = %v, want [SIGINT]", setup.killCalls)
		}
		if got := setup.target.ListenerCount(coresession.SignalInt); got != 0 {
			t.Fatalf("listener count = %d, want 0", got)
		}
	})

	t.Run("uninstall removes both handlers and cancels the grace timer", func(t *testing.T) {
		setup := setupSignalFlush(30)
		setup.target.On(coresession.SignalTerm, func() {})
		setup.target.emit(coresession.SignalTerm)
		setup.uninstall()
		time.Sleep(120 * time.Millisecond)
		if len(setup.killCalls) != 0 {
			t.Fatalf("killSelf = %v, want none", setup.killCalls)
		}
		if got := setup.target.ListenerCount(coresession.SignalInt); got != 0 {
			t.Fatalf("SIGINT listener count = %d, want 0", got)
		}
	})
}
