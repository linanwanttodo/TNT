// 文件用途：在持久 shell 会话中运行命令（前台/后台切换、沙箱提示、交互输入），
// 以及创建后台 shell 任务。
//
// 来源：core/tools/commandRuntime.ts
package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/sandbox"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// PersistentShellOptions 是 runInPersistentShell 的选项。
type PersistentShellOptions struct {
	Timeout       *float64
	Signal        context.Context
	Context       *ToolRunContext
	MaxChars      int
	MaxLines      int
	ParallelCount int
	// Input 是命令启动时喂给 stdin 的内容（nil 表示不喂）。
	Input *string
}

// BackgroundJobHandle 是后台任务句柄的最小视图。
type BackgroundJobHandle struct {
	ID string
}

// JobManagerPort 是后台任务服务端口。
type JobManagerPort interface {
	CreateJob(command, kind, sessionID string) *BackgroundJobHandle
	StartJob(jobID, shell string, args []string, cwd string) bool
	MarkJobRunning(jobID string)
	RegisterCancelHook(jobID string, hook func())
	AppendOutput(jobID, data string)
	CompleteJob(jobID string, exitCode int)
	FailJob(jobID string, err string)
}

// jobManagerHook 注入后台任务管理器；对应批次落盘后改为直接调用。
var jobManagerHook func() JobManagerPort

// SetJobManagerHook 注入后台任务管理器（宿主在启动时接线）。
func SetJobManagerHook(hook func() JobManagerPort) {
	jobManagerHook = hook
}

// CommandRuntimeSessionID 返回当前轮会话 id；没有注入引擎服务时返回空串。
func CommandRuntimeSessionID(ctx context.Context) string {
	if ctx != nil {
		if _, ok := engine.TryEngineServices(ctx); ok {
			return engine.CurrentEngineSessionID(ctx)
		}
	}
	return ""
}

// RunInPersistentShell 在持久 shell 中运行命令，处理转后台、沙箱与交互提示。
func RunInPersistentShell(command string, options PersistentShellOptions) string {
	utils.EmitBashToolStarted()
	liveOutput := NewLiveToolOutput(options.Context)
	// 只有本次调用能把自身移到后台：信号是进程级的，已排队或已结束的运行不能被接管。
	runToken := &struct{}{}
	movedToBackground := false
	defer func() {
		if !movedToBackground {
			liveOutput.Flush()
		}
		liveOutput.Dispose()
		utils.EmitBashToolEnded()
	}()

	session := GetShellSession()
	ownerSessionID := CommandRuntimeSessionID(options.Signal)
	backgroundJobID := ""
	backgroundOutput := ""
	moveFailure := ""

	moveToBackground := func() {
		if backgroundJobID != "" || moveFailure != "" {
			return
		}
		if !session.OwnsPending(runToken) {
			return
		}
		if !session.CanDetach(runToken) {
			moveFailure = "the shell has no running command to move"
			return
		}
		var manager JobManagerPort
		if jobManagerHook != nil {
			manager = jobManagerHook()
		}
		if manager == nil {
			moveFailure = "the limit of 5 concurrent background jobs was reached"
			return
		}
		job := manager.CreateJob(command, "shell", ownerSessionID)
		if job == nil {
			moveFailure = "the limit of 5 concurrent background jobs was reached"
			return
		}
		emittedLength := 0
		detached := session.Detach(ShellDetachHandlers{
			OnOutput: func(chunk string) {
				emittedLength += len(chunk)
				manager.AppendOutput(job.ID, chunk)
			},
			OnFinish: func(result ShellRunResult) {
				tail := ""
				if emittedLength < len(result.Output) {
					tail = result.Output[emittedLength:]
				}
				if tail != "" {
					manager.AppendOutput(job.ID, tail)
				}
				if result.TimedOut {
					manager.FailJob(job.ID, "The command timed out before it finished.")
				} else if result.Aborted {
					manager.FailJob(job.ID, "The command was stopped before it finished.")
				} else if result.ExitCode == nil {
					manager.FailJob(job.ID, "The shell session ended before the command finished.")
				} else {
					manager.CompleteJob(job.ID, *result.ExitCode)
				}
			},
		}, runToken)
		if detached == nil {
			manager.FailJob(job.ID, "The shell could not detach the running command.")
			moveFailure = "the shell could not detach the running command"
			return
		}
		emittedLength = len(detached.OutputSoFar)
		// 取消任务必须能触达会话中的命令（它不在本服务拥有的子进程里）。
		manager.RegisterCancelHook(job.ID, func() {
			session.StopDetached(runToken)
		})
		manager.MarkJobRunning(job.ID)
		manager.AppendOutput(job.ID, detached.OutputSoFar)
		backgroundJobID = job.ID
		backgroundOutput = detached.OutputSoFar
		movedToBackground = true
		liveOutput.Dispose()
	}

	unsubscribe := utils.BackgroundSignal.On("backgroundRequested", func(args ...any) { moveToBackground() })
	defer unsubscribe()

	runOptions := ShellRunOptions{
		TimeoutMs: int(ResolveBashTimeoutMs(options.Timeout)),
		Signal:    options.Signal,
		Token:     runToken,
		OnData: func(chunk string) {
			liveOutput.Append(chunk)
		},
		OnInputRequest: func(prompt InteractivePrompt, signal context.Context) (shellInputOutcome, error) {
			outcome := RequestCommandInput(prompt, command, signal)
			return shellInputOutcome{Status: outcome.Status, Value: outcome.Value}, nil
		},
	}
	if options.Input != nil {
		runOptions.StdinData = options.Input
	}
	result := session.Run(command, runOptions)

	if backgroundJobID != "" {
		ReportOutcome(options.Context, ToolRunStatusBackground)
		outputSoFar := PresentBashOutput(backgroundOutput, BashOutputLimits{
			MaxChars:      options.MaxChars,
			MaxLines:      options.MaxLines,
			ParallelCount: options.ParallelCount,
		})
		return sandbox.WithSandboxNotice(session.SandboxNotice(),
			fmt.Sprintf("Command moved to background. Job ID: %s\nOutput so far:\n%s\nUse CheckBackgroundJob(%q) to check status.",
				backgroundJobID, outputSoFar, backgroundJobID))
	}

	output := PresentBashOutput(result.Output, BashOutputLimits{
		MaxChars:      options.MaxChars,
		MaxLines:      options.MaxLines,
		ParallelCount: options.ParallelCount,
	})
	if result.ExitCode != nil && *result.ExitCode != 0 {
		output = fmt.Sprintf("Exit code %d\n%s", *result.ExitCode, output)
	}
	if moveFailure != "" {
		output = strings.TrimRight(output, "\n") + fmt.Sprintf("\n\n[Could not move to background: %s. The command ran to completion in the foreground instead.]", moveFailure)
	}
	// shell 会以“未正常结束的运行”的文本作为结果返回，看起来像普通结果；
	// 这里说明它如何结束，避免调用方从输出里猜。
	ReportShellOutcome(options.Context, result.TimedOut, result.Aborted)
	return sandbox.WithSandboxNotice(session.SandboxNotice(), output)
}

// RunCommandInBackgroundResult 是后台启动的结果。
type RunCommandInBackgroundResult struct {
	Success bool
	JobID   string
	Error   string
	Notice  string
}

// RunCommandInBackground 用 rtk 重写后创建后台 shell 任务并启动。
func RunCommandInBackground(rawCommand string, sessionID string, ctx context.Context) RunCommandInBackgroundResult {
	if sessionID == "" {
		sessionID = CommandRuntimeSessionID(ctx)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	command := rawCommand
	if rewritten, ok := utils.RewriteCommandWithRtk(ctx, rawCommand); ok {
		command = rewritten
	}
	var manager JobManagerPort
	if jobManagerHook != nil {
		manager = jobManagerHook()
	}
	if manager == nil {
		return RunCommandInBackgroundResult{Success: false, Error: "Cannot create background job: limit of 5 concurrent jobs reached"}
	}
	job := manager.CreateJob(command, "shell", sessionID)
	if job == nil {
		return RunCommandInBackgroundResult{Success: false, Error: "Cannot create background job: limit of 5 concurrent jobs reached"}
	}
	shellCommand := GetShellCommand(command)
	policy := sandbox.SandboxPolicyFromEnv(ctx)
	sandboxed, err := sandbox.WrapWithSandbox(ctx, shellCommand.Shell, shellCommand.Args, &policy, workspaceRoot())
	if err != nil {
		manager.FailJob(job.ID, err.Error())
		return RunCommandInBackgroundResult{Success: false, Error: err.Error()}
	}
	if !manager.StartJob(job.ID, sandboxed.Command, sandboxed.Args, workspaceRoot()) {
		return RunCommandInBackgroundResult{Success: false, Error: fmt.Sprintf("Failed to start background job %s", job.ID)}
	}
	return RunCommandInBackgroundResult{
		Success: true,
		JobID:   job.ID,
		Notice:  stringValuePtr(sandboxed.Notice),
	}
}

func stringValuePtr(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
