// 终端命令执行：本地用登录 shell（Windows 用 PowerShell）执行命令，
// 支持流式部分输出、2 分钟超时（先 SIGTERM 再 5 秒后 SIGKILL）、后台运行与远程终端委托。
// 来源：core/tools/implementations/runTerminalCommand.ts
package implementations

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DefaultToolTimeoutMs 是终端命令默认超时：2 分钟。
const DefaultToolTimeoutMs = 120_000

// Go 版测试需要缩短超时与杀进程宽限期；生产保持 TS 常量。
var (
	toolTimeoutMs        = DefaultToolTimeoutMs
	sigkillGracePeriodMs = 5_000
)

const terminalItemName = "Terminal"
const terminalItemDescription = "Terminal command output"

// getDecodedOutput 按平台解码输出，避免 Windows 中文乱码：
// Windows 先按 UTF-8 解，出现替换字符则改按 GBK；其余平台直接转字符串。
func getDecodedOutput(data []byte) string {
	if runtime.GOOS == "windows" {
		out, err := simplifiedchinese.GBK.NewDecoder().Bytes(data)
		if err == nil {
			utf8Text := string(data)
			if !strings.ContainsRune(utf8Text, '\uFFFD') {
				return utf8Text
			}
			return string(out)
		}
		out, _ = simplifiedchinese.GBK.NewDecoder().Bytes(data)
		return string(out)
	}
	return string(data)
}

// getShellCommand 选择 shell 与参数。Unix/macOS 用登录 shell 以加载 .bashrc/.zshrc；
// Windows 用 PowerShell。命令作为单个参数传入固定 shell 二进制，不做拼接。
func getShellCommand(command string) (string, []string) {
	if runtime.GOOS == "windows" {
		return "powershell.exe", []string{"-NoLogo", "-ExecutionPolicy", "Bypass", "-Command", command}
	}
	userShell := os.Getenv("SHELL")
	if userShell == "" {
		userShell = "/bin/bash"
	}
	return userShell, []string{"-l", "-c", command}
}

func fileURLToPath(raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if parsed.Scheme != "file" {
		return "", fmt.Errorf("not a file URL: %s", raw)
	}
	pathValue := parsed.Path
	if runtime.GOOS == "windows" {
		// 兼容 file://C:/... 这种把盘符写进 host 的 URI。
		if len(parsed.Host) == 2 && parsed.Host[1] == ':' {
			pathValue = parsed.Host + pathValue
		}
		if len(pathValue) >= 3 && pathValue[0] == '/' && pathValue[2] == ':' {
			pathValue = strings.ReplaceAll(pathValue[1:], "/", "\\")
		}
		// 无盘符的 POSIX 路径保持原样，不把 /home/... 变成 \home\...。
	}
	return pathValue, nil
}

// resolveWorkingDirectory 从工作区地址解析工作目录；无可用工作区时回退到
// HOME / USERPROFILE / 当前目录，最后回退到系统临时目录。
func resolveWorkingDirectory(workspaceDirs []string) string {
	var fileWorkspaceDir string
	for _, dir := range workspaceDirs {
		if strings.HasPrefix(dir, "file:/") {
			fileWorkspaceDir = dir
			break
		}
	}
	if fileWorkspaceDir != "" {
		if resolved, err := fileURLToPath(fileWorkspaceDir); err == nil {
			return resolved
		}
	}

	for _, dir := range workspaceDirs {
		if strings.Contains(dir, "://") && !strings.HasPrefix(dir, "file:/") {
			if parsed, err := url.Parse(dir); err == nil {
				return parsed.Path
			}
		}
	}

	if home := os.Getenv("HOME"); home != "" {
		return home
	}
	if profile := os.Getenv("USERPROFILE"); profile != "" {
		return profile
	}
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return os.TempDir()
}

// getColorEnv 追加彩色输出环境变量。
func getColorEnv() []string {
	env := append([]string{}, os.Environ()...)
	env = append(env,
		"FORCE_COLOR=1",
		"COLORTERM=truecolor",
		"TERM=xterm-256color",
		"CLICOLOR=1",
		"CLICOLOR_FORCE=1",
	)
	return env
}

// cmdTerminalProcess 把 os/exec 进程适配为 util.TerminalProcess。
type cmdTerminalProcess struct {
	cmd       *exec.Cmd
	done      chan struct{}
	mu        sync.Mutex
	exited    bool
	callbacks []func()
}

func (p *cmdTerminalProcess) markExited() {
	p.mu.Lock()
	if p.exited {
		p.mu.Unlock()
		return
	}
	p.exited = true
	callbacks := p.callbacks
	p.callbacks = nil
	p.mu.Unlock()
	for _, callback := range callbacks {
		callback()
	}
}

func (p *cmdTerminalProcess) IsRunning() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

func (p *cmdTerminalProcess) Kill(signal syscall.Signal) error {
	if p.cmd == nil || p.cmd.Process == nil {
		return nil
	}
	if signal == syscall.SIGKILL {
		return p.cmd.Process.Kill()
	}
	// Windows 上 SIGTERM 由 Signal 返回不支持的错误；忽略，等待后续 Kill。
	_ = p.cmd.Process.Signal(signal)
	return nil
}

func (p *cmdTerminalProcess) OnExit(callback func()) {
	p.mu.Lock()
	if p.exited {
		p.mu.Unlock()
		callback()
		return
	}
	p.callbacks = append(p.callbacks, callback)
	p.mu.Unlock()
}

// partialOutputAdapter 把 core.ToolExtras.OnPartialOutput 适配为 util 需要的 []any 版本。
func partialOutputAdapter(onPartialOutput func(toolCallID string, contextItems []core.ContextItem)) func(string, []any) {
	if onPartialOutput == nil {
		return nil
	}
	return func(toolCallID string, contextItems []any) {
		items := make([]core.ContextItem, 0, len(contextItems))
		for _, raw := range contextItems {
			if item, ok := raw.(core.ContextItem); ok {
				items = append(items, item)
			}
		}
		onPartialOutput(toolCallID, items)
	}
}

func terminalItem(content, status string) core.ContextItem {
	return core.ContextItem{
		Name:        terminalItemName,
		Description: terminalItemDescription,
		Content:     content,
		Status:      status,
	}
}

// RunTerminalCommandImpl 是 run_terminal_command 工具的实现。
func RunTerminalCommandImpl(ctx context.Context, args map[string]any, extras core.ToolExtras) ([]core.ContextItem, error) {
	command, err := implGetStringArg(args, "command", false)
	if err != nil {
		return nil, err
	}
	// rtk 知道更紧凑的等价命令时改走 rtk；缺失或没有改写时保持原命令。
	if rewritten, ok := util.RewriteCommandWithRtk(command); ok {
		command = rewritten
	}

	waitForCompletionPtr, err := implGetBooleanArg(args, "waitForCompletion", false)
	if err != nil {
		return nil, err
	}
	waitForCompletion := true
	if waitForCompletionPtr != nil {
		waitForCompletion = *waitForCompletionPtr
	}

	ideInfo, err := extras.IDE.GetIdeInfo(ctx)
	if err != nil {
		return nil, err
	}
	toolCallID := extras.ToolCallID

	localOnly := ideInfo.RemoteName == "" || ideInfo.RemoteName == "local"
	if localOnly {
		if extras.OnPartialOutput != nil {
			return runTerminalCommandStreaming(ctx, command, waitForCompletion, toolCallID, extras)
		}
		return runTerminalCommandNonStreaming(ctx, command, waitForCompletion, toolCallID, extras)
	}

	// 远程环境（SSH、WSL、Dev Container、Codespaces 等）交给 IDE 集成终端执行；
	// 远程暂不支持输出捕获与等待完成。
	if err := extras.IDE.RunCommand(ctx, command, nil); err != nil {
		return nil, err
	}
	return []core.ContextItem{{
		Name:        terminalItemName,
		Description: terminalItemDescription,
		Content:     "Command executed in remote terminal. Output capture is not yet available for remote environments.",
		Status:      "Command executed",
	}}, nil
}

func runTerminalCommandStreaming(
	ctx context.Context,
	command string,
	waitForCompletion bool,
	toolCallID string,
	extras core.ToolExtras,
) ([]core.ContextItem, error) {
	workspaceDirs, err := extras.IDE.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	cwd := resolveWorkingDirectory(workspaceDirs)

	var outputMu sync.Mutex
	terminalOutput := ""
	appendOutput := func(text string) string {
		outputMu.Lock()
		defer outputMu.Unlock()
		terminalOutput += text
		return terminalOutput
	}
	currentOutput := func() string {
		outputMu.Lock()
		defer outputMu.Unlock()
		return terminalOutput
	}

	if !waitForCompletion && extras.OnPartialOutput != nil {
		status := "Command is running in the background..."
		extras.OnPartialOutput(toolCallID, []core.ContextItem{{
			Name:        terminalItemName,
			Description: terminalItemDescription,
			Content:     "",
			Status:      status,
		}})
	}

	shell, shellArgs := getShellCommand(command)
	cmd := exec.Command(shell, shellArgs...)
	cmd.Dir = cwd
	cmd.Env = getColorEnv()

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	handle := &cmdTerminalProcess{cmd: cmd, done: make(chan struct{})}
	exitCh := make(chan int, 1)
	go func() {
		waitErr := cmd.Wait()
		exitCh <- terminalExitCode(waitErr)
		close(handle.done)
		handle.markExited()
	}()

	if toolCallID != "" && waitForCompletion {
		util.MarkProcessAsRunning(toolCallID, handle, partialOutputAdapter(extras.OnPartialOutput), terminalOutput)
	}

	streamStatus := ""
	if !waitForCompletion {
		streamStatus = "Command is running in the background..."
	}

	var readers sync.WaitGroup
	readPipe := func(pipe io.Reader, isStderr bool) {
		defer readers.Done()
		buf := make([]byte, 32*1024)
		for {
			n, readErr := pipe.Read(buf)
			if n > 0 {
				if util.IsProcessBackgrounded(toolCallID) {
					continue
				}
				chunk := getDecodedOutput(buf[:n])
				output := appendOutput(chunk)
				if toolCallID != "" && waitForCompletion {
					util.UpdateProcessOutput(toolCallID, output)
				}
				if extras.OnPartialOutput != nil {
					if isStderr {
						extras.OnPartialOutput(toolCallID, []core.ContextItem{{
							Name:        terminalItemName,
							Description: terminalItemDescription,
							Content:     output,
						}})
					} else {
						extras.OnPartialOutput(toolCallID, []core.ContextItem{{
							Name:        terminalItemName,
							Description: terminalItemDescription,
							Content:     output,
							Status:      streamStatus,
						}})
					}
				}
			}
			if readErr != nil {
				return
			}
		}
	}
	readers.Add(2)
	go readPipe(stdoutPipe, false)
	go readPipe(stderrPipe, true)

	var timeoutTimer *time.Timer
	var sigkillTimer *time.Timer
	var timerMu sync.Mutex
	clearTimers := func() {
		timerMu.Lock()
		defer timerMu.Unlock()
		if timeoutTimer != nil {
			timeoutTimer.Stop()
		}
		if sigkillTimer != nil {
			sigkillTimer.Stop()
		}
	}

	isRunning := func() bool { return handle.IsRunning() }

	if waitForCompletion {
		timeoutTimer = time.AfterFunc(time.Duration(toolTimeoutMs)*time.Millisecond, func() {
			if !isRunning() {
				return
			}
			output := appendOutput("\n[Timeout: process killed after 2 minutes]\n")
			if extras.OnPartialOutput != nil {
				extras.OnPartialOutput(toolCallID, []core.ContextItem{{
					Name:        terminalItemName,
					Description: terminalItemDescription,
					Content:     output,
					Status:      "Command timed out",
				}})
			}
			_ = handle.Kill(syscall.SIGTERM)
			timerMu.Lock()
			sigkillTimer = time.AfterFunc(time.Duration(sigkillGracePeriodMs)*time.Millisecond, func() {
				if isRunning() {
					_ = handle.Kill(syscall.SIGKILL)
				}
			})
			timerMu.Unlock()
		})
	}

	if !waitForCompletion {
		status := "Command is running in the background..."
		// 后台命令：先返回，后续由 watcher 更新 UI。
		go func() {
			code := <-exitCh
			readers.Wait()
			cleanupTracking(toolCallID)
			if extras.OnPartialOutput != nil {
				status := "\nBackground command completed"
				if code != 0 {
					status = fmt.Sprintf("\nBackground command failed with exit code %d", code)
				}
				extras.OnPartialOutput(toolCallID, []core.ContextItem{{
					Name:        terminalItemName,
					Description: terminalItemDescription,
					Content:     currentOutput(),
					Status:      status,
				}})
			}
		}()
		return []core.ContextItem{{
			Name:        terminalItemName,
			Description: terminalItemDescription,
			Content:     currentOutput(),
			Status:      status,
		}}, nil
	}

	code := <-exitCh
	readers.Wait()
	clearTimers()
	cleanupTracking(toolCallID)
	if code == 0 {
		return []core.ContextItem{terminalItem(currentOutput(), "Command completed")}, nil
	}
	return []core.ContextItem{terminalItem(currentOutput(), fmt.Sprintf("Command failed with exit code %d", code))}, nil
}

// terminalExitCode 把退出错误转成 shell 约定退出码：被信号终止时补 128+signal，
// 避免把 SIGTERM 等信号退出报成 -1。
func terminalExitCode(waitErr error) int {
	if waitErr == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if !errors.As(waitErr, &exitErr) {
		return -1
	}
	if exitErr.ProcessState != nil {
		if status, ok := exitErr.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return 128 + int(status.Signal())
		}
	}
	return exitErr.ExitCode()
}

func cleanupTracking(toolCallID string) {
	if toolCallID == "" {
		return
	}
	if util.IsProcessBackgrounded(toolCallID) {
		util.RemoveBackgroundedProcess(toolCallID)
		return
	}
	util.RemoveRunningProcess(toolCallID)
}

func runTerminalCommandNonStreaming(
	ctx context.Context,
	command string,
	waitForCompletion bool,
	toolCallID string,
	extras core.ToolExtras,
) ([]core.ContextItem, error) {
	workspaceDirs, err := extras.IDE.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	cwd := resolveWorkingDirectory(workspaceDirs)

	if !waitForCompletion {
		shell, shellArgs := getShellCommand(command)
		cmd := exec.Command(shell, shellArgs...)
		cmd.Dir = cwd
		cmd.Env = getColorEnv()
		cmd.Stdout = nil
		cmd.Stderr = nil
		if err := cmd.Start(); err != nil {
			status := "Command failed with: " + err.Error()
			return []core.ContextItem{{Name: terminalItemName, Description: terminalItemDescription, Content: status, Status: status}}, nil
		}
		handle := &cmdTerminalProcess{cmd: cmd, done: make(chan struct{})}
		go func() {
			_ = cmd.Wait()
			close(handle.done)
			handle.markExited()
			if util.IsProcessBackgrounded(toolCallID) {
				util.RemoveBackgroundedProcess(toolCallID)
			}
		}()
		status := "Command is running in the background..."
		return []core.ContextItem{{Name: terminalItemName, Description: terminalItemDescription, Content: status, Status: status}}, nil
	}

	shell, shellArgs := getShellCommand(command)
	cmd := exec.Command(shell, shellArgs...)
	cmd.Dir = cwd
	cmd.Env = getColorEnv()

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return failedTerminalResult(err.Error()), nil
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return failedTerminalResult(err.Error()), nil
	}
	if err := cmd.Start(); err != nil {
		return failedTerminalResult(err.Error()), nil
	}

	handle := &cmdTerminalProcess{cmd: cmd, done: make(chan struct{})}
	exitCh := make(chan int, 1)
	go func() {
		waitErr := cmd.Wait()
		exitCh <- terminalExitCode(waitErr)
		close(handle.done)
		handle.markExited()
	}()

	if toolCallID != "" {
		util.MarkProcessAsRunning(toolCallID, handle, nil, "")
	}

	var stdout, stderr strings.Builder
	var outMu sync.Mutex
	var readers sync.WaitGroup
	collect := func(pipe io.Reader, target *strings.Builder) {
		defer readers.Done()
		buf := make([]byte, 32*1024)
		for {
			n, readErr := pipe.Read(buf)
			if n > 0 {
				text := getDecodedOutput(buf[:n])
				outMu.Lock()
				target.WriteString(text)
				outMu.Unlock()
			}
			if readErr != nil {
				return
			}
		}
	}
	readers.Add(2)
	go collect(stdoutPipe, &stdout)
	go collect(stderrPipe, &stderr)

	isRunning := func() bool { return handle.IsRunning() }
	var timeoutTimer *time.Timer
	var sigkillTimer *time.Timer
	var timerMu sync.Mutex
	timeoutTimer = time.AfterFunc(time.Duration(toolTimeoutMs)*time.Millisecond, func() {
		if !isRunning() {
			return
		}
		outMu.Lock()
		stderr.WriteString("\n[Timeout: process killed after 2 minutes]\n")
		outMu.Unlock()
		_ = handle.Kill(syscall.SIGTERM)
		timerMu.Lock()
		sigkillTimer = time.AfterFunc(time.Duration(sigkillGracePeriodMs)*time.Millisecond, func() {
			if isRunning() {
				_ = handle.Kill(syscall.SIGKILL)
			}
		})
		timerMu.Unlock()
	})

	code := <-exitCh
	readers.Wait()
	if timeoutTimer != nil {
		timeoutTimer.Stop()
	}
	timerMu.Lock()
	if sigkillTimer != nil {
		sigkillTimer.Stop()
	}
	timerMu.Unlock()
	if toolCallID != "" {
		util.RemoveRunningProcess(toolCallID)
	}

	outMu.Lock()
	stdoutText := stdout.String()
	stderrText := stderr.String()
	outMu.Unlock()

	if code == 0 {
		return []core.ContextItem{terminalItem(stdoutText, "Command completed")}, nil
	}
	message := fmt.Sprintf("Command failed with exit code %d", code)
	content := stderrText
	if content == "" {
		content = "TntError: " + message
	}
	return []core.ContextItem{terminalItem(content, "Command failed with: "+message)}, nil
}

func failedTerminalResult(message string) []core.ContextItem {
	return []core.ContextItem{terminalItem("TntError: "+message, "Command failed with: "+message)}
}
