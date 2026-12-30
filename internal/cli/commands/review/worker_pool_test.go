// 评审子进程登记/结束的 parity 测试。
// 来源：extensions/cli/src/commands/review/workerPool.test.ts
package review

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

// TestWorkerPoolHelperProcess 是假 worker：被启动后常驻，直到父进程结束它。
func TestWorkerPoolHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	for {
		time.Sleep(time.Second)
	}
}

type startedWorker struct {
	cmd    *exec.Cmd
	exited chan struct{}
}

func startFakeWorker(t *testing.T) *startedWorker {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestWorkerPoolHelperProcess$")
	cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	worker := &startedWorker{cmd: cmd, exited: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(worker.exited)
	}()
	return worker
}

func (w *startedWorker) alive() bool {
	select {
	case <-w.exited:
		return false
	default:
		return true
	}
}

func (w *startedWorker) kill() {
	if w.cmd.Process != nil {
		_ = w.cmd.Process.Kill()
	}
	select {
	case <-w.exited:
	case <-time.After(2 * time.Second):
	}
}

func waitForCondition(read func() bool, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if read() {
			return true
		}
		time.Sleep(25 * time.Millisecond)
	}
	return read()
}

func TestReviewWorkerPool(t *testing.T) {
	t.Cleanup(func() { KillTrackedWorkers() })

	t.Run("kills a tracked worker when the process exits", func(t *testing.T) {
		// Go 没有 process exit 事件：退出路径显式调用 KillTrackedWorkers，
		// 这里验证同一个结束路径。
		worker := startFakeWorker(t)
		t.Cleanup(worker.kill)
		TrackWorker(worker.cmd)
		if !worker.alive() {
			t.Fatal("worker should be alive")
		}

		KillTrackedWorkers()
		if !waitForCondition(func() bool { return !worker.alive() }, 4*time.Second) {
			t.Fatal("worker did not exit after KillTrackedWorkers")
		}
		if TrackedWorkerCount() != 0 {
			t.Fatalf("tracked count = %d", TrackedWorkerCount())
		}
	})

	t.Run("leaves an untracked worker alone, since its run finished", func(t *testing.T) {
		worker := startFakeWorker(t)
		t.Cleanup(worker.kill)
		TrackWorker(worker.cmd)
		UntrackWorker(worker.cmd)

		KillTrackedWorkers()
		time.Sleep(150 * time.Millisecond)
		if !worker.alive() {
			t.Fatal("untracked worker should still be alive")
		}
		if TrackedWorkerCount() != 0 {
			t.Fatalf("tracked count = %d", TrackedWorkerCount())
		}
	})

	t.Run("reports how many it stopped", func(t *testing.T) {
		worker := startFakeWorker(t)
		t.Cleanup(worker.kill)
		TrackWorker(worker.cmd)

		if count := KillTrackedWorkers(); count != 1 {
			t.Fatalf("count = %d, want 1", count)
		}
		if count := KillTrackedWorkers(); count != 0 {
			t.Fatalf("second count = %d, want 0", count)
		}
	})
}
