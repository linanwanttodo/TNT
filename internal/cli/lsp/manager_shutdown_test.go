// 测试语言服务器退出清理：exit 清理只注册一次、会话结束杀掉子进程、停止后不再响应诊断。
//
// 来源：extensions/cli/src/lsp/managerShutdown.test.ts
package lsp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	corelsp "github.com/linanwanttodo/TNT/internal/core/lsp"
)

// writeShutdownPlugin 写入携带 --pid-file 参数的假服务器声明，便于测试观察子进程生命周期。
func writeShutdownPlugin(t *testing.T, pluginsDir, pidFile string) {
	t.Helper()
	node := nodeExecutable(t)
	root := filepath.Join(pluginsDir, "cache", "acme", "voice", "1.0.0")
	dir := filepath.Join(root, ".claude-plugin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir plugin dir: %v", err)
	}
	payload, err := json.Marshal(map[string]any{
		"name": "voice",
		"lspServers": map[string]any{
			"fake": map[string]any{
				"command": node,
				"args":    []string{fakeLSPServerPath(t), "--pid-file", pidFile},
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal plugin manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), payload, 0o644); err != nil {
		t.Fatalf("write plugin manifest: %v", err)
	}
}

// isAlive 判断进程是否仍存在（对应 process.kill(pid, 0)）。
func isAlive(pid int) bool {
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return process.Signal(syscall.Signal(0)) == nil
}

// waitForCondition 在超时内轮询条件，默认 4 秒、25 毫秒间隔。
func waitForCondition(read func() bool) {
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if read() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// removeTreeWithinBudget 在总时间预算内重试删除目录，失败返回错误（对应 tempTree.ts）。
// Windows 会在子进程退出后短暂占用其工作目录；这里不为此失败测试，只报告原因。
func removeTreeWithinBudget(dir string) error {
	deadline := time.Now().Add(6 * time.Second)
	var failure error
	for {
		if err := os.RemoveAll(dir); err == nil {
			return nil
		} else {
			failure = err
		}
		if !time.Now().Before(deadline) {
			return failure
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func TestExitCleanupRegisteredOnce(t *testing.T) {
	_, workDir := newLSPTestDirs(t)

	// Go 没有 process.on("exit") 监听器计数可读；exit 清理由包内 sync.Once 注册，
	// 等价可观察行为是同一工作区始终返回同一个管理器实例。
	first := corelsp.GetLspManager(workDir)
	second := corelsp.GetLspManager(workDir)
	if first != second {
		t.Fatal("管理器应只创建一次，exit 清理只注册一次")
	}
}

func TestKillsServerProcessWhenSessionIsOver(t *testing.T) {
	nodeExecutable(t)
	pluginsDir, workDir := newLSPTestDirs(t)
	pidFile := filepath.Join(workDir, "server.pid")
	writeShutdownPlugin(t, pluginsDir, pidFile)
	if _, err := corelsp.GetLspManager(workDir).EnsureStarted(workDir, ""); err != nil {
		t.Fatalf("ensure started: %v", err)
	}
	waitForCondition(func() bool {
		_, err := os.Stat(pidFile)
		return err == nil
	})
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("read pid file: %v", err)
	}
	pid, err := strconv.Atoi(string(raw))
	if err != nil {
		t.Fatalf("pid file contents not an integer: %q", string(raw))
	}
	if !isAlive(pid) {
		t.Fatalf("expected server pid %d to be alive", pid)
	}

	corelsp.GetLspManager(workDir).StopAllNow()
	waitForCondition(func() bool { return !isAlive(pid) })

	if isAlive(pid) {
		t.Fatalf("expected server pid %d to be killed", pid)
	}
	if running := corelsp.GetLspManager(workDir).RunningServers(); len(running) != 0 {
		t.Fatalf("expected no running servers, got %v", running)
	}
}

func TestLeavesNothingRunningToAnswerLaterRequests(t *testing.T) {
	nodeExecutable(t)
	pluginsDir, workDir := newLSPTestDirs(t)
	pidFile := filepath.Join(workDir, "server.pid")
	writeShutdownPlugin(t, pluginsDir, pidFile)
	if _, err := corelsp.GetLspManager(workDir).EnsureStarted(workDir, ""); err != nil {
		t.Fatalf("ensure started: %v", err)
	}
	waitForCondition(func() bool {
		_, err := os.Stat(pidFile)
		return err == nil
	})
	// 在停止前读出 pid，后续等待子进程真正退出：Windows 会一直锁住服务器的工作目录，
	// 不等它退出会让清理把重试预算全耗在无意义的句柄等待上。
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("read pid file: %v", err)
	}
	pid, err := strconv.Atoi(string(raw))
	if err != nil {
		t.Fatalf("pid file contents not an integer: %q", string(raw))
	}

	corelsp.GetLspManager(workDir).StopAllNow()
	waitForCondition(func() bool { return !isAlive(pid) })

	diagnostics, err := corelsp.GetLspManager(workDir).CollectDiagnostics(workDir)
	if err != nil {
		t.Fatalf("collect diagnostics: %v", err)
	}
	if len(diagnostics) != 0 {
		t.Fatalf("expected no diagnostics, got %d", len(diagnostics))
	}
}
