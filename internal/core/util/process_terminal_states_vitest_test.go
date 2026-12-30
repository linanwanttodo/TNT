// 终端进程状态测试：后台标记、前台进程增删改、取消（SIGTERM/SIGKILL）与批量取消。
// 来源：core/util/processTerminalStates.vitest.ts
package util

import (
	"sync"
	"syscall"
	"testing"
	"time"
)

type mockTerminalProcess struct {
	mu          sync.Mutex
	pid         int
	killed      bool
	running     bool
	signals     []syscall.Signal
	exitHandler []func()
	onKill      func(signal syscall.Signal)
}

func newMockProcess(pid int) *mockTerminalProcess {
	return &mockTerminalProcess{pid: pid, running: true}
}

func (p *mockTerminalProcess) Kill(signal syscall.Signal) error {
	p.mu.Lock()
	p.signals = append(p.signals, signal)
	p.killed = true
	onKill := p.onKill
	p.mu.Unlock()
	if onKill != nil {
		onKill(signal)
	}
	return nil
}

func (p *mockTerminalProcess) IsRunning() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

func (p *mockTerminalProcess) OnExit(callback func()) {
	p.mu.Lock()
	p.exitHandler = append(p.exitHandler, callback)
	p.mu.Unlock()
}

func (p *mockTerminalProcess) emitExit() {
	p.mu.Lock()
	p.running = false
	handlers := append([]func(){}, p.exitHandler...)
	p.mu.Unlock()
	for _, handler := range handlers {
		handler()
	}
}

func (p *mockTerminalProcess) killCalls() []syscall.Signal {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]syscall.Signal(nil), p.signals...)
}

func hasSignal(signals []syscall.Signal, signal syscall.Signal) bool {
	for _, s := range signals {
		if s == signal {
			return true
		}
	}
	return false
}

func resetTerminalStates() {
	for _, id := range GetAllRunningProcessIDs() {
		RemoveRunningProcess(id)
	}
	for _, id := range GetAllBackgroundedProcessIDs() {
		RemoveBackgroundedProcess(id)
	}
}

func TestProcessTerminalStates(t *testing.T) {
	cleanup := func() {
		resetTerminalStates()
		processKillGracePeriod = 5 * time.Second
	}
	t.Cleanup(cleanup)

	t.Run("marks and removes backgrounded processes", func(t *testing.T) {
		resetTerminalStates()
		MarkProcessAsBackgrounded("test-123")
		if !IsProcessBackgrounded("test-123") || IsProcessBackgrounded("test-456") {
			t.Error("background state wrong")
		}
		RemoveBackgroundedProcess("test-123")
		if IsProcessBackgrounded("test-123") {
			t.Error("background state not removed")
		}
		RemoveBackgroundedProcess("non-existent")
	})

	t.Run("handles multiple backgrounded processes", func(t *testing.T) {
		resetTerminalStates()
		MarkProcessAsBackgrounded("test-123")
		MarkProcessAsBackgrounded("test-456")
		if !IsProcessBackgrounded("test-123") || !IsProcessBackgrounded("test-456") || IsProcessBackgrounded("test-789") {
			t.Error("background states wrong")
		}
		RemoveBackgroundedProcess("test-123")
		if IsProcessBackgrounded("test-123") || !IsProcessBackgrounded("test-456") {
			t.Error("state after removal wrong")
		}
	})

	t.Run("marks a foreground process as running", func(t *testing.T) {
		resetTerminalStates()
		process := newMockProcess(123)
		var callbackCalls int
		MarkProcessAsRunning("test-123", process, func(string, []any) { callbackCalls++ }, "initial output")
		if !IsProcessRunning("test-123") || GetRunningProcess("test-123") != process {
			t.Error("process not marked running")
		}
		if callbackCalls != 0 {
			t.Error("callback should not be invoked on mark")
		}
	})

	t.Run("handles process without callback or initial output", func(t *testing.T) {
		resetTerminalStates()
		process := newMockProcess(123)
		MarkProcessAsRunning("test-123", process, nil)
		if !IsProcessRunning("test-123") || GetRunningProcess("test-123") != process {
			t.Error("process not marked running")
		}
		if IsProcessRunning("test-456") {
			t.Error("other id should not be running")
		}
	})

	t.Run("updates output and handles missing process", func(t *testing.T) {
		resetTerminalStates()
		process := newMockProcess(123)
		MarkProcessAsRunning("test-123", process, nil, "initial")
		UpdateProcessOutput("test-123", "updated output")
		UpdateProcessOutput("non-existent", "some output")
	})

	t.Run("removes a process from running state", func(t *testing.T) {
		resetTerminalStates()
		process := newMockProcess(123)
		MarkProcessAsRunning("test-123", process, nil)
		RemoveRunningProcess("test-123")
		if IsProcessRunning("test-123") || GetRunningProcess("test-123") != nil {
			t.Error("process not removed")
		}
		RemoveRunningProcess("test-123")
		if GetRunningProcess("non-existent") != nil {
			t.Error("missing process should be nil")
		}
	})

	t.Run("cancels a running terminal command", func(t *testing.T) {
		resetTerminalStates()
		process := newMockProcess(123)
		MarkProcessAsRunning("test-123", process, nil)
		if err := KillTerminalProcess("test-123"); err != nil {
			t.Fatal(err)
		}
		if !hasSignal(process.killCalls(), syscall.SIGTERM) {
			t.Error("SIGTERM not sent")
		}
		// 进程真正退出前条目保留，方便重复取消。
		if !IsProcessRunning("test-123") {
			t.Error("entry should remain until exit")
		}
		process.emitExit()
		if IsProcessRunning("test-123") {
			t.Error("entry should be removed on exit")
		}
	})

	t.Run("handles cancelling non-existent or exited process", func(t *testing.T) {
		resetTerminalStates()
		if err := KillTerminalProcess("non-existent"); err != nil {
			t.Fatal(err)
		}
		process := newMockProcess(123)
		process.running = false
		MarkProcessAsRunning("test-123", process, nil)
		if err := KillTerminalProcess("test-123"); err != nil {
			t.Fatal(err)
		}
		if len(process.killCalls()) != 0 {
			t.Error("exited process should not be killed")
		}
		if IsProcessRunning("test-123") {
			t.Error("exited process should be removed")
		}
	})

	t.Run("sends SIGKILL after timeout if process not killed", func(t *testing.T) {
		resetTerminalStates()
		processKillGracePeriod = 15 * time.Millisecond
		process := newMockProcess(123)
		process.onKill = func(signal syscall.Signal) {
			if signal == syscall.SIGKILL {
				process.mu.Lock()
				process.running = false
				process.mu.Unlock()
			}
		}
		MarkProcessAsRunning("test-123", process, nil)
		if err := KillTerminalProcess("test-123"); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(time.Second)
		for !hasSignal(process.killCalls(), syscall.SIGKILL) && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		signals := process.killCalls()
		if !hasSignal(signals, syscall.SIGTERM) || !hasSignal(signals, syscall.SIGKILL) {
			t.Errorf("signals = %v, want SIGTERM and SIGKILL", signals)
		}
	})

	t.Run("does not send SIGKILL if process exited before timeout", func(t *testing.T) {
		resetTerminalStates()
		processKillGracePeriod = 30 * time.Millisecond
		process := newMockProcess(123)
		MarkProcessAsRunning("test-123", process, nil)
		if err := KillTerminalProcess("test-123"); err != nil {
			t.Fatal(err)
		}
		process.emitExit()
		time.Sleep(60 * time.Millisecond)
		signals := process.killCalls()
		if len(signals) != 1 || signals[0] != syscall.SIGTERM {
			t.Errorf("signals = %v, want only SIGTERM", signals)
		}
	})

	t.Run("gets all running and backgrounded ids", func(t *testing.T) {
		resetTerminalStates()
		MarkProcessAsRunning("test-123", newMockProcess(123), nil)
		MarkProcessAsRunning("test-456", newMockProcess(456), nil)
		running := GetAllRunningProcessIDs()
		if len(running) != 2 {
			t.Errorf("running = %v", running)
		}
		MarkProcessAsBackgrounded("test-123")
		MarkProcessAsBackgrounded("test-456")
		backgrounded := GetAllBackgroundedProcessIDs()
		if len(backgrounded) != 2 {
			t.Errorf("backgrounded = %v", backgrounded)
		}
		resetTerminalStates()
		if len(GetAllRunningProcessIDs()) != 0 || len(GetAllBackgroundedProcessIDs()) != 0 {
			t.Error("reset should clear lists")
		}
	})

	t.Run("cancels multiple and all running commands", func(t *testing.T) {
		resetTerminalStates()
		p1 := newMockProcess(123)
		p2 := newMockProcess(456)
		MarkProcessAsRunning("test-123", p1, nil)
		MarkProcessAsRunning("test-456", p2, nil)
		if err := KillMultipleTerminalProcesses([]string{"test-123", "test-456"}); err != nil {
			t.Fatal(err)
		}
		if !hasSignal(p1.killCalls(), syscall.SIGTERM) || !hasSignal(p2.killCalls(), syscall.SIGTERM) {
			t.Error("multiple cancel did not send SIGTERM")
		}
		p1.emitExit()
		p2.emitExit()
		if IsProcessRunning("test-123") || IsProcessRunning("test-456") {
			t.Error("processes still running")
		}

		resetTerminalStates()
		p3 := newMockProcess(789)
		MarkProcessAsRunning("test-789", p3, nil)
		cancelled := KillAllRunningTerminalProcesses()
		if len(cancelled) != 1 || cancelled[0] != "test-789" {
			t.Errorf("cancelled = %v", cancelled)
		}
		p3.emitExit()

		resetTerminalStates()
		if len(KillAllRunningTerminalProcesses()) != 0 {
			t.Error("expected empty list")
		}
	})

	t.Run("clears all background processes", func(t *testing.T) {
		resetTerminalStates()
		MarkProcessAsBackgrounded("test-123")
		MarkProcessAsBackgrounded("test-456")
		if len(GetAllBackgroundedProcessIDs()) != 2 {
			t.Error("expected 2 background processes")
		}
		ClearAllBackgroundProcesses()
		if len(GetAllBackgroundedProcessIDs()) != 0 || IsProcessBackgrounded("test-123") || IsProcessBackgrounded("test-456") {
			t.Error("background processes not cleared")
		}
	})
}
