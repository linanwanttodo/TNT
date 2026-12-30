// 进程退出时的后台任务清理：杀掉任务进程树、可重复清扫、取消忽略 SIGTERM 的任务。
// 来源：extensions/cli/src/services/backgroundJobService.cleanup.test.ts
package services

import (
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

const (
	helperEnvMode    = "TNT_BGJOB_HELPER"
	helperEnvPIDFile = "TNT_BGJOB_PIDFILE"
	helperEnvChild   = "TNT_BGJOB_CHILD_PIDFILE"
)

// TestBackgroundJobHelperProcess 是被后台任务拉起的子进程入口：
// 写出自己的 pid 后常驻，供清理测试观察它是否被杀掉。
func TestBackgroundJobHelperProcess(t *testing.T) {
	mode := os.Getenv(helperEnvMode)
	if mode == "" {
		return
	}
	switch mode {
	case "pid-writer":
		pidFile := os.Getenv(helperEnvPIDFile)
		_ = os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())), 0o644)
	case "parent-child":
		child := exec.Command(os.Args[0], "-test.run=TestBackgroundJobHelperProcess")
		child.Env = append(os.Environ(),
			helperEnvMode+"=pid-writer",
			helperEnvPIDFile+"="+os.Getenv(helperEnvChild),
		)
		if err := child.Start(); err != nil {
			os.Exit(2)
		}
		content := strconv.Itoa(os.Getpid()) + " " + strconv.Itoa(child.Process.Pid)
		_ = os.WriteFile(os.Getenv(helperEnvPIDFile), []byte(content), 0o644)
	case "trap-sigterm":
		signal.Ignore(syscall.SIGTERM)
		_ = os.WriteFile(os.Getenv(helperEnvPIDFile), []byte(strconv.Itoa(os.Getpid())), 0o644)
	}
	select {}
}

func isProcessAlive(pid int) bool {
	if runtime.GOOS == "windows" {
		return false
	}
	return syscall.Kill(pid, 0) == nil
}

func readPIDFile(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read pid file: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatalf("parse pid: %v", err)
	}
	return pid
}

func readParentChildPIDs(t *testing.T, path string) (int, int) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read pid file: %v", err)
	}
	fields := strings.Fields(string(data))
	if len(fields) != 2 {
		t.Fatalf("expected parent and child pid, got %q", string(data))
	}
	parent, _ := strconv.Atoi(fields[0])
	child, _ := strconv.Atoi(fields[1])
	return parent, child
}

func waitForPIDFile(t *testing.T, path string) {
	t.Helper()
	waitUntil(t, 5*time.Second, func() bool {
		_, err := os.Stat(path)
		return err == nil
	})
}

func TestBackgroundJobCleanupOnExit(t *testing.T) {
	t.Run("registers an exit sweep when the service is created", func(t *testing.T) {
		// 单例与后续实例共享同一次退出登记（sync.Once），再次构造不重复挂载。
		// shortcut: utils 未暴露退出回调数量，无法像 TS 那样断言 listenerCount 不变；
		// 这里只断言重复构造安全且单例可用。
		_ = coreservices.NewBackgroundJobService()
		if coreservices.NewBackgroundJobService() == nil {
			t.Fatalf("expected instance")
		}
	})

	t.Run("kills a running job when the process exits", func(t *testing.T) {
		service := coreservices.BackgroundJobServiceInstance
		workDir := t.TempDir()
		pidFile := filepath.Join(workDir, "job.pid")
		t.Setenv(helperEnvMode, "pid-writer")
		t.Setenv(helperEnvPIDFile, pidFile)
		t.Setenv(helperEnvChild, filepath.Join(workDir, "child.pid"))

		job := service.CreateJob(os.Args[0]+" -test.run=TestBackgroundJobHelperProcess", "shell", "")
		if job == nil {
			t.Fatalf("create job failed")
		}
		started := service.StartJob(job.ID, os.Args[0], []string{"-test.run=TestBackgroundJobHelperProcess"}, "")
		if started == nil {
			t.Fatalf("start job failed")
		}
		waitForPIDFile(t, pidFile)
		pid := readPIDFile(t, pidFile)
		if runtime.GOOS != "windows" && !isProcessAlive(pid) {
			t.Fatalf("helper process should be alive")
		}

		utils.RunShutdownCallbacks()
		if runtime.GOOS != "windows" {
			waitUntil(t, 5*time.Second, func() bool { return !isProcessAlive(pid) })
			if isProcessAlive(pid) {
				t.Fatalf("helper process should be killed")
			}
		}
		waitUntil(t, 5*time.Second, func() bool { return service.GetRunningJobCount() == 0 })
		t.Cleanup(func() { service.KillAllJobs() })
	})

	t.Run("survives being swept twice, as a graceful exit followed by the hook does", func(t *testing.T) {
		service := coreservices.BackgroundJobServiceInstance
		defer service.KillAllJobs()
		service.KillAllJobs()
		utils.RunShutdownCallbacks()
	})
}

func TestBackgroundJobProcessControl(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX 进程组清扫在 Windows 上不适用（对应 TS posixIt）")
	}

	t.Run("sweeps the processes a job started, not only the job", func(t *testing.T) {
		service := coreservices.BackgroundJobServiceInstance
		workDir := t.TempDir()
		pidFile := filepath.Join(workDir, "group.pid")
		t.Setenv(helperEnvMode, "parent-child")
		t.Setenv(helperEnvPIDFile, pidFile)
		t.Setenv(helperEnvChild, filepath.Join(workDir, "child.pid"))

		job := service.CreateJob("group sweep", "shell", "")
		started := service.StartJob(job.ID, os.Args[0], []string{"-test.run=TestBackgroundJobHelperProcess"}, "")
		if started == nil {
			t.Fatalf("start job failed")
		}
		waitForPIDFile(t, pidFile)
		_, childPID := readParentChildPIDs(t, pidFile)
		if !isProcessAlive(childPID) {
			t.Fatalf("child process should be alive")
		}

		utils.RunShutdownCallbacks()
		waitUntil(t, 5*time.Second, func() bool { return !isProcessAlive(childPID) })
		if isProcessAlive(childPID) {
			t.Fatalf("child process should be killed")
		}
		t.Cleanup(func() { service.KillAllJobs() })
	})

	t.Run("cancels a job that ignores SIGTERM", func(t *testing.T) {
		service := coreservices.BackgroundJobServiceInstance
		workDir := t.TempDir()
		pidFile := filepath.Join(workDir, "trap.pid")
		t.Setenv(helperEnvMode, "trap-sigterm")
		t.Setenv(helperEnvPIDFile, pidFile)

		job := service.CreateJob("trapped job", "shell", "")
		started := service.StartJob(job.ID, os.Args[0], []string{"-test.run=TestBackgroundJobHelperProcess"}, "")
		if started == nil {
			t.Fatalf("start job failed")
		}
		waitForPIDFile(t, pidFile)
		pid := readPIDFile(t, pidFile)

		if !service.CancelJob(job.ID, "") {
			t.Fatalf("cancel should succeed")
		}
		// 升级窗口在 TS 为 5 秒；8 秒允许调度延迟。
		waitUntil(t, 8*time.Second, func() bool { return !isProcessAlive(pid) })
		if isProcessAlive(pid) {
			t.Fatalf("trapped process should be killed")
		}
		t.Cleanup(func() { service.KillAllJobs() })
	})

	t.Run("cancels the processes a job started", func(t *testing.T) {
		service := coreservices.BackgroundJobServiceInstance
		workDir := t.TempDir()
		pidFile := filepath.Join(workDir, "cancel-group.pid")
		t.Setenv(helperEnvMode, "parent-child")
		t.Setenv(helperEnvPIDFile, pidFile)
		t.Setenv(helperEnvChild, filepath.Join(workDir, "child.pid"))

		job := service.CreateJob("cancel group", "shell", "")
		started := service.StartJob(job.ID, os.Args[0], []string{"-test.run=TestBackgroundJobHelperProcess"}, "")
		if started == nil {
			t.Fatalf("start job failed")
		}
		waitForPIDFile(t, pidFile)
		_, childPID := readParentChildPIDs(t, pidFile)

		service.CancelJob(job.ID, "")
		waitUntil(t, 5*time.Second, func() bool { return !isProcessAlive(childPID) })
		if isProcessAlive(childPID) {
			t.Fatalf("child process should be killed")
		}
		t.Cleanup(func() { service.KillAllJobs() })
	})
}
