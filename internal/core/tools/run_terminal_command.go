// Bash 工具：执行终端命令，支持持久 shell、一次性 shell、编辑器终端执行器、
// 后台作业、交互提示、超时与取消、沙箱包装与输出截断。
// 来源：core/tools/runTerminalCommand.ts
package tools

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/sandbox"
	"github.com/linanwanttodo/TNT/internal/core/telemetry"
	"github.com/linanwanttodo/TNT/internal/core/terminal"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

// createJobWithProcessHook 由宿主注入（JobManager 在 services 包，tools 不能反向导入）。
// shortcut: CLI 启动时需要调用 SetTerminalHooks 注入 createJobWithProcess（尚未接线），
// 否则用户要求“转到后台”会退化为前台继续运行。
var createJobWithProcessHook func(command string, cmd *exec.Cmd, stdout, kind, sessionID string) *BackgroundJobInfo

// BackgroundJobInfo 是后台作业的最小信息。
type BackgroundJobInfo struct {
	ID string
}

// SetTerminalHooks 注入一次性命令转后台的实现。
func SetTerminalHooks(createJobWithProcess func(command string, cmd *exec.Cmd, stdout, kind, sessionID string) *BackgroundJobInfo) {
	if createJobWithProcess != nil {
		createJobWithProcessHook = createJobWithProcess
	}
}

func presentOutput(output string, maxChars, maxLines, parallelCount int) string {
	return PresentBashOutput(output, BashOutputLimits{MaxChars: maxChars, MaxLines: maxLines, ParallelCount: parallelCount})
}

func currentEngineSessionID(ctx context.Context) string {
	defer func() { recover() }()
	if ctx == nil {
		ctx = context.Background()
	}
	return engine.CurrentEngineSessionID(ctx)
}

// runTerminalCommandTool 是 Bash 工具。
var runTerminalCommandTool = Tool{
	Name:        "Bash",
	DisplayName: "Bash",
	Description: `Executes a terminal command and returns the output

Commands are automatically executed from the current working directory, so there's no need to change directories with 'cd' commands.

USE THE DEDICATED TOOL WHEN ONE EXISTS - a shell pipeline loses the guard, the diff and the indexing that the tool gives you:
- Read a file with Read, not cat, head, tail or sed. A large file is read in sections with start_line/end_line, not with 'sed -n'.
- Change a file with Edit, MultiEdit or Write, not sed, awk or 'echo >'.
- Look for code with Search or CodebaseSearch, and list files with List, rather than grep, rg or find.
- Put text meant for the user in your reply, not in echo or printf.

HOW TO SHAPE A COMMAND:
- Prefer absolute paths and quote any path that can contain spaces. Avoid 'cd': the working directory is already the project, and a chain of commands shares one shell.
- Join commands that depend on each other with '&&', so a failure stops the chain. Use ';' only when the later commands may run regardless of it. Never separate commands with a newline.
- git: create a new commit rather than '--amend'. When a pre-commit hook fails, no commit happened, and amending would rewrite the previous one - fix the cause and commit again. Do not use 'git status -uall'; on a large tree it can exhaust memory. Commit, push or open a pull request only when the user asks for it.

GIT SAFETY - these rewrite history, lose work or commit things nobody asked for, so do them only when the user explicitly requested that exact action:
- Never force-push ('git push --force' or '--force-with-lease'), never reset hard, never 'git checkout -- .' or 'git clean -fd' unless the user named that destructive operation; they discard uncommitted work that is not yours to remove.
- Stage specific files by path ('git add path/one path/two'). Never use 'git add -A', 'git add .' or 'git commit -a': a broad add commits build output, secrets, unrelated changes or the user's own edits.
- Never bypass hooks with '--no-verify' and never change git config (identity, hooks, remote URLs). When a hook fails, fix what it reports and commit again.
- Write commit messages with a quoted heredoc so newlines, quotes and backticks survive:
  git commit -m "$(cat <<'EOF'
  Short summary line

  Body explaining why.
  EOF
  )"
- Never commit, push or open a pull request unless the user asks for it. Do not amend a commit that was already pushed or that the user did not ask you to change.

WHAT COMES BACK:
- The output returns to you, not reliably to the user, so anything that matters has to be repeated in your answer.
- Interactive commands and prompts:
  - Prefer flags that make a command non-interactive: apt-get/dnf/yum install or upgrade with -y, docker with -y, pip with --no-input, git with GIT_TERMINAL_PROMPT=0, and non-interactive flags for rm, ssh and editor-opening commands. Do not run TUI commands ('git rebase -i', 'git add -i', an editor, less, top) in the foreground.
  - If a command still stops at a prompt, TNT watches its output: a y/n confirmation or a value prompt appears in the user's input box so they can answer it, and a long wait at a prompt no longer runs to the timeout. When you already know a non-secret confirmation, pass it in advance with the input parameter (for example input: "y\n").
  - A password or passphrase prompt is answered only by the user, masked, and never shown to you. Never guess, request or put a password or sudo password in input. Prefer 'sudo -n' when credentials may already be cached; sudo needs 'sudo -S' to read a password from stdin, and if it reports that a terminal is required, ask the user to run the command themselves.
  - There is no terminal to answer a prompt for a background job: a command started with run_in_background gets no interactive answers, so pass non-interactive flags there.
- A command expected to run for minutes (a build, a test suite, a server) belongs in the background: pass run_in_background=true and poll it with CheckBackgroundJob instead of blocking the turn on it. Output longer than the inline limit is truncated to its tail, with the full output saved to a file whose path the result names.
`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"command"},
		Properties: map[string]ParameterSchema{
			"command": {
				Type:        "string",
				Description: "The command to execute in the terminal.",
			},
			"input": {
				Type:        "string",
				Description: "Optional text fed to the command's standard input, followed by a newline. Use it to pre-answer a non-secret prompt you already know, such as a y/n confirmation. Never put a password, passphrase or other secret here: password prompts are shown to the user to type. Ignored by run_in_background.",
			},
			"timeout": {
				Type:        "number",
				Description: "Optional timeout in seconds of no output (default 180, max 600). Use this parameter for commands that take longer than the default timeout.",
			},
			"fresh": {
				Type:        "boolean",
				Description: "Run in a one-shot shell instead of the conversation's persistent shell. The persistent shell keeps cwd and exported variables between commands; use this only when a command must not affect that state.",
			},
			"run_in_background": {
				Type:        "boolean",
				Description: "Run the command as a background job and return its job ID immediately; check on it with CheckBackgroundJob. Use for long builds, test suites and servers.",
			},
		},
	},
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	EvaluateToolCallPolicy: func(basePolicy any, parsedArgs map[string]any) any {
		policy, ok := basePolicy.(terminal_security.ToolPolicy)
		if !ok {
			if s, ok := basePolicy.(string); ok {
				policy = terminal_security.ToolPolicy(s)
			}
		}
		command, _ := parsedArgs["command"].(string)
		return terminal_security.EvaluateTerminalCommandSecurity(policy, command)
	},
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		command, _ := args["command"].(string)
		if command == "" {
			return PreprocessToolCallResult{}, errors.New(formatToolError(
				i18n.T("tools.commandArgRequired", nil),
				"there is no command to run",
				"pass the shell command as the command argument",
			))
		}
		truncated := command
		if len(truncated) > 60 {
			truncated = truncated[:60] + "..."
		}
		return PreprocessToolCallResult{
			Args:    args,
			Preview: []ToolCallPreview{{Type: "text", Content: "Will run: " + truncated}},
		}, nil
	},
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		return runTerminalCommandRun(args, runCtx)
	},
}

func bashFloatArg(args map[string]any, key string) *float64 {
	raw, ok := args[key]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case float64:
		return &v
	case int:
		f := float64(v)
		return &f
	}
	return nil
}

func bashBoolArg(args map[string]any, key string) bool {
	raw, ok := args[key]
	if !ok {
		return false
	}
	b, _ := raw.(bool)
	return b
}

func runTerminalCommandRun(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
	ctx := ctxSignal(runCtx)
	rawCommand, _ := args["command"].(string)
	var input *string
	if v, ok := args["input"].(string); ok {
		input = &v
	}
	timeout := bashFloatArg(args, "timeout")
	fresh := bashBoolArg(args, "fresh")
	runInBackground := bashBoolArg(args, "run_in_background")

	if runCtx != nil && runCtx.Signal != nil && runCtx.Signal.Err() != nil {
		ReportOutcome(runCtx, ToolRunStatusAborted)
		return "[Command not started: the run reached its time limit.]", nil
	}
	ownerSessionID := currentEngineSessionID(ctx)

	if runInBackground {
		result := RunCommandInBackground(rawCommand, ownerSessionID, ctx)
		if !result.Success || result.JobID == "" {
			errMessage := result.Error
			if errMessage == "" {
				errMessage = "the background job could not be created"
			}
			return nil, errors.New(formatToolError(
				"the command was not started in the background",
				errMessage,
				"list the running jobs with CheckBackgroundJob (no job_id), wait for one to finish, or run the command in the foreground",
			))
		}
		ReportOutcome(runCtx, ToolRunStatusBackground)
		var notice *string
		if result.Notice != "" {
			notice = &result.Notice
		}
		return sandbox.WithSandboxNotice(notice,
			fmt.Sprintf("Command started in background. Job ID: %s\nUse CheckBackgroundJob(%q) to check its status and output.", result.JobID, result.JobID)), nil
	}

	command := rawCommand
	if rewritten, ok := utils.RewriteCommandWithRtk(ctx, rawCommand); ok && rewritten != "" {
		command = rewritten
	}
	parallelCount := 1
	var contextWindow *int
	if runCtx != nil {
		if runCtx.ParallelToolCallCount > 0 {
			parallelCount = runCtx.ParallelToolCallCount
		}
		contextWindow = runCtx.ContextWindow
	}
	baseMaxChars := GetBashMaxChars(contextWindow)
	baseMaxLines := GetBashMaxLines()
	maxChars := baseMaxChars / parallelCount
	maxLines := baseMaxLines / parallelCount

	runner := terminal.GetTerminalRunner()
	if runner != nil {
		shellCmd := GetShellCommand(command)
		timeoutMs := ResolveBashTimeoutMs(timeout)
		notice := sandbox.UnappliedSandboxNotice(ctx, "the editor terminal runs the command without the CLI sandbox.")
		utils.EmitBashToolStarted()
		defer utils.EmitBashToolEnded()
		result, err := runner.Run(ctx, terminal.TerminalRunOptions{
			Shell:     shellCmd.Shell,
			Args:      shellCmd.Args,
			Cwd:       workspaceRoot(),
			TimeoutMs: timeoutMs,
			SessionId: ownerSessionID,
		})
		if err != nil {
			return nil, err
		}
		output := presentOutput(result.Output, maxChars, maxLines, parallelCount)
		if result.BackgroundJobId != "" {
			ReportOutcome(runCtx, ToolRunStatusBackground)
			return sandbox.WithSandboxNotice(notice,
				fmt.Sprintf("Command moved to background. Job ID: %s\nOutput so far:\n%s\nUse CheckBackgroundJob(%q) to check status. The editor terminal stays open, so answer any prompt there.",
					result.BackgroundJobId, output, result.BackgroundJobId)), nil
		}
		if result.Signal != nil {
			output += fmt.Sprintf("\n\nTerminated by signal %s.", *result.Signal)
			ReportOutcome(runCtx, ToolRunStatusTerminated)
		} else if result.ExitCode != nil && *result.ExitCode != 0 {
			output = fmt.Sprintf("Exit code %d\n%s", *result.ExitCode, output)
		}
		if result.TimedOut {
			output += fmt.Sprintf("\n\n[Command timed out after %d seconds of no output. Next step: re-run with a larger timeout (max 600), or with run_in_background=true and poll CheckBackgroundJob.]", (timeoutMs+500)/1000)
			ReportOutcome(runCtx, ToolRunStatusTimeout)
		}
		return sandbox.WithSandboxNotice(notice, output), nil
	}

	if !fresh && ShouldUseShellSession() {
		return RunInPersistentShell(command, PersistentShellOptions{
			Timeout:       timeout,
			Signal:        ctx,
			Context:       runCtx,
			MaxChars:      maxChars,
			MaxLines:      maxLines,
			ParallelCount: parallelCount,
			Input:         input,
		}), nil
	}

	return runOneShotTerminalCommand(runCtx, command, input, timeout, ownerSessionID, maxChars, maxLines, parallelCount)
}

func runOneShotTerminalCommand(runCtx *ToolRunContext, command string, input *string, timeout *float64, ownerSessionID string, maxChars, maxLines, parallelCount int) (ToolRunResult, error) {
	ctx := ctxSignal(runCtx)
	utils.EmitBashToolStarted()
	defer utils.EmitBashToolEnded()

	shellCmd := GetShellCommand(command)
	policy := sandbox.SandboxPolicyFromEnv(ctx)
	wrapped, err := sandbox.WrapWithSandbox(ctx, shellCmd.Shell, shellCmd.Args, &policy, workspaceRoot())
	if err != nil {
		return nil, err
	}
	liveOutput := NewLiveToolOutput(runCtx)
	defer liveOutput.Dispose()

	cmd := exec.Command(wrapped.Command, wrapped.Args...)
	cmd.Dir = workspaceRoot()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, errors.New(formatToolError(
			"the command could not be started",
			err.Error(),
			"check that the shell and the command exist, then retry",
		))
	}

	var mu sync.Mutex
	stdout := ""
	stderr := ""
	promptCheckedLength := 0
	inputPending := false
	var timeoutTimer *time.Timer
	done := make(chan struct{})
	type runResult struct {
		output string
		err    error
	}
	resultCh := make(chan runResult, 1)
	resolved := false

	finish := func(output string, err error) {
		mu.Lock()
		if resolved {
			mu.Unlock()
			return
		}
		resolved = true
		if timeoutTimer != nil {
			timeoutTimer.Stop()
		}
		mu.Unlock()
		resultCh <- runResult{output, err}
	}
	// claim 在杀进程之前先认领结果：Kill 会让 Wait 立刻返回并抢先用旧输出收尾，
	// 导致这里还没来得及 ReportOutcome，调用方就看到空结果。
	claim := func() bool {
		mu.Lock()
		defer mu.Unlock()
		if resolved {
			return false
		}
		resolved = true
		if timeoutTimer != nil {
			timeoutTimer.Stop()
		}
		return true
	}

	killProcess := func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}

	timeoutMs := ResolveBashTimeoutMs(timeout)
	var resetTimeout func()
	resetTimeout = func() {
		mu.Lock()
		if resolved {
			mu.Unlock()
			return
		}
		if timeoutTimer != nil {
			timeoutTimer.Stop()
		}
		timeoutTimer = time.AfterFunc(time.Duration(timeoutMs)*time.Millisecond, func() {
			mu.Lock()
			if resolved {
				mu.Unlock()
				return
			}
			resolved = true
			if timeoutTimer != nil {
				timeoutTimer.Stop()
			}
			combined := stdout
			if stderr != "" {
				combined += "\nStderr: " + stderr
			}
			mu.Unlock()
			killProcess()
			combined += fmt.Sprintf("\n\n[Command timed out after %d seconds of no output. Next step: re-run with a larger timeout (max 600), or with run_in_background=true and poll CheckBackgroundJob.]", timeoutMs/1000)
			ReportOutcome(runCtx, ToolRunStatusTimeout)
			resultCh <- runResult{presentOutput(combined, maxChars, maxLines, parallelCount), nil}
		})
		mu.Unlock()
	}

	stopOnAbort := func() {
		if !claim() {
			return
		}
		mu.Lock()
		combined := stdout
		if stderr != "" {
			combined += "\nStderr: " + stderr
		}
		mu.Unlock()
		killProcess()
		combined += "\n\n[Command stopped: the run reached its time limit.]"
		ReportOutcome(runCtx, ToolRunStatusAborted)
		resultCh <- runResult{presentOutput(combined, maxChars, maxLines, parallelCount), nil}
	}
	if runCtx != nil && runCtx.Signal != nil {
		if runCtx.Signal.Err() != nil {
			stopOnAbort()
		} else {
			stopCtx := context.AfterFunc(runCtx.Signal, stopOnAbort)
			defer stopCtx()
		}
	}

	var moveToBackground func()
	unsubscribe := utils.BackgroundSignal.On("backgroundRequested", func(args ...any) {
		if moveToBackground != nil {
			moveToBackground()
		}
	})
	defer unsubscribe()

	moveToBackground = func() {
		mu.Lock()
		if resolved {
			mu.Unlock()
			return
		}
		outputSoFar := stdout
		mu.Unlock()
		if createJobWithProcessHook == nil {
			ReportOutcome(runCtx, ToolRunStatusBackground)
			finish(fmt.Sprintf("Failed to move to background (job limit reached). Command continues in foreground.\nOutput so far: %s",
				presentOutput(outputSoFar, maxChars, maxLines, parallelCount)), nil)
			return
		}
		job := createJobWithProcessHook(command, cmd, outputSoFar, "shell", ownerSessionID)
		if job != nil {
			ReportOutcome(runCtx, ToolRunStatusBackground)
			finish(fmt.Sprintf("Command moved to background. Job ID: %s\nOutput so far:\n%s\nUse CheckBackgroundJob(%q) to check status.",
				job.ID, presentOutput(outputSoFar, maxChars, maxLines, parallelCount), job.ID), nil)
			return
		}
		ReportOutcome(runCtx, ToolRunStatusBackground)
		finish(fmt.Sprintf("Failed to move to background (job limit reached). Command continues in foreground.\nOutput so far: %s",
			presentOutput(outputSoFar, maxChars, maxLines, parallelCount)), nil)
	}

	resetTimeout()

	go func() {
		buf := make([]byte, 8192)
		for {
			n, err := stdoutPipe.Read(buf)
			if n > 0 {
				mu.Lock()
				stdout += string(buf[:n])
				combined := stdout
				if stderr != "" {
					combined += "\nStderr: " + stderr
				}
				mu.Unlock()
				liveOutput.Replace(combined)
				resetTimeout()
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		buf := make([]byte, 8192)
		for {
			n, err := stderrPipe.Read(buf)
			if n > 0 {
				mu.Lock()
				stderr += string(buf[:n])
				mu.Unlock()
				resetTimeout()
			}
			if err != nil {
				return
			}
		}
	}()

	if input != nil {
		data := *input
		if !strings.HasSuffix(data, "\n") {
			data += "\n"
		}
		_, _ = io.WriteString(stdin, data)
	}
	_ = promptCheckedLength
	_ = inputPending

	go func() {
		waitErr := cmd.Wait()
		mu.Lock()
		if resolved {
			mu.Unlock()
			close(done)
			return
		}
		code := 0
		if cmd.ProcessState != nil {
			code = cmd.ProcessState.ExitCode()
		}
		combined := stdout
		if stderr != "" {
			combined += "\nStderr: " + stderr
		}
		mu.Unlock()
		if code != 0 && stderr != "" {
			finish(fmt.Sprintf("Error (exit code %d): the command failed.\n%s\nNext step: fix the cause named in the output above, then re-run the command.",
				code, presentOutput(combined, maxChars, maxLines, parallelCount)), nil)
			close(done)
			return
		}
		if code == 0 && waitErr == nil {
			if telemetry.IsGitCommitCommand(command) {
				telemetry.TelemetryServiceInstance.RecordCommitCreated()
			} else if telemetry.IsPullRequestCommand(command) {
				telemetry.TelemetryServiceInstance.RecordPullRequestCreated()
			}
		}
		presented := presentOutput(stdout, maxChars, maxLines, parallelCount)
		if code != 0 {
			presented = fmt.Sprintf("Exit code %d\n%s", code, presented)
		}
		finish(presented, nil)
		close(done)
	}()

	result := <-resultCh
	liveOutput.Flush()
	return sandbox.WithSandboxNotice(wrapped.Notice, result.output), result.err
}

var _ = util.ParseEnvNumber
