// 宿主侧执行：在任务工作区里以无头方式启动 tnt CLI。
// 二进制来自 TNT_CLI_PATH，否则找 PATH 上的 `tnt`；若都不存在，
// 运行会在历史里留下明确错误，而不是假装执行过。
//
// 来源：core/scheduled/host.ts
package scheduled

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"sync"
)

// SpawnCliExecutor 返回一个执行器：启动 tnt CLI 的 -p 模式来跑任务。
func SpawnCliExecutor() TaskExecutor {
	return func(task ScheduledTask, _ string) (TaskExecutionResult, error) {
		bin := os.Getenv("TNT_CLI_PATH")
		if bin == "" {
			bin = "tnt"
		}
		args := []string{"-p", task.Prompt}
		if task.Model != nil && *task.Model != "" {
			args = append(args, "--model", *task.Model)
		}
		// bypass 模式除了 mode 之外还需要显式开关，否则 CLI 会拒绝运行。
		args = append(args, "--permission-mode", task.PermissionMode)
		if task.PermissionMode == "bypassPermissions" {
			args = append(args, "--dangerously-skip-permissions")
		}
		cmd := exec.Command(bin, args...)
		cmd.Dir = task.Workspace
		cmd.Env = append(os.Environ(), "TNT_SCHEDULED_TASK_ID="+task.ID)
		if task.CodeMode != nil && *task.CodeMode {
			cmd.Env = append(cmd.Env, "TNT_CODE_MODE=1")
		}
		var buf bytes.Buffer
		cmd.Stdout = &tailWriter{buf: &buf, limit: 4000}
		cmd.Stderr = &tailWriter{buf: &buf, limit: 4000}
		if err := cmd.Start(); err != nil {
			return TaskExecutionResult{}, fmt.Errorf("cannot start tnt CLI (%s): %s. Install the CLI or set TNT_CLI_PATH.", bin, err.Error())
		}
		err := cmd.Wait()
		exitCode := 1
		if err == nil {
			exitCode = 0
		} else if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		}
		tail := buf.String()
		return TaskExecutionResult{ExitCode: exitCode, OutputTail: &tail}, nil
	}
}

// tailWriter 把输出追加到缓冲并只保留最后 limit 字节。
type tailWriter struct {
	buf   *bytes.Buffer
	limit int
}

func (w *tailWriter) Write(p []byte) (int, error) {
	_, _ = w.buf.Write(p)
	if s := w.buf.String(); len(s) > w.limit {
		w.buf.Reset()
		_, _ = w.buf.WriteString(s[len(s)-w.limit:])
	}
	return len(p), nil
}

var (
	hostMu    sync.Mutex
	scheduler *Scheduler
)

// StartScheduledHost 在当前宿主进程启动调度器（编辑器扩展）。
// 单实例锁让额外窗口成为跟随者：它们仍能列出/编辑任务，但只有领导者触发。
// 编辑器关闭后触发停止，直到另一个宿主运行；需要与编辑器无关的运行请用
// `tnt schedule daemon`。
func StartScheduledHost(owner string, notify func(record RunRecord)) *Scheduler {
	hostMu.Lock()
	defer hostMu.Unlock()
	if scheduler != nil {
		return scheduler
	}
	scheduler = NewScheduler(SchedulerOptions{
		Store:         NewScheduledStore(),
		Owner:         owner,
		Execute:       SpawnCliExecutor(),
		OnRunFinished: notify,
	})
	scheduler.Start()
	return scheduler
}
