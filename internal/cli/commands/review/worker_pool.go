// 评审子进程登记表：父进程退出时统一结束仍在跑的评审 worker，
// 避免留下孤儿进程。Go 没有 Node 的 process exit 事件，
// 因此在 review 命令的退出路径上显式调用 KillTrackedWorkers。
//
// 来源：extensions/cli/src/commands/review/workerPool.ts
package review

import (
	"os/exec"
	"runtime"
	"sync"
	"syscall"
)

var (
	workersMu      sync.Mutex
	trackedWorkers = map[*exec.Cmd]struct{}{}
)

// TrackWorker 登记一个评审子进程。
func TrackWorker(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	workersMu.Lock()
	trackedWorkers[cmd] = struct{}{}
	workersMu.Unlock()
}

// UntrackWorker 注销一个已完成/已放弃的子进程。
func UntrackWorker(cmd *exec.Cmd) {
	workersMu.Lock()
	delete(trackedWorkers, cmd)
	workersMu.Unlock()
}

// KillTrackedWorkers 结束所有登记的子进程并返回被要求停止的数量。
func KillTrackedWorkers() int {
	workersMu.Lock()
	count := len(trackedWorkers)
	snapshot := make([]*exec.Cmd, 0, count)
	for cmd := range trackedWorkers {
		snapshot = append(snapshot, cmd)
	}
	trackedWorkers = map[*exec.Cmd]struct{}{}
	workersMu.Unlock()

	for _, cmd := range snapshot {
		if cmd.Process == nil {
			continue
		}
		// 已经退出的 worker 不需要再做任何事。
		if runtime.GOOS == "windows" {
			_ = cmd.Process.Kill()
		} else {
			_ = cmd.Process.Signal(syscall.SIGTERM)
		}
	}
	return count
}

// TrackedWorkerCount 返回当前登记的 worker 数。
func TrackedWorkerCount() int {
	workersMu.Lock()
	defer workersMu.Unlock()
	return len(trackedWorkers)
}
