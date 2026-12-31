// 持久 POSIX shell 会话：保持 cd/export 状态，命令通过唯一结束标记结算；
// 支持超时、取消、交互提示、转后台（detach）与结束标记解析。
// 来源：core/tools/shellSession.ts
package tools

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/sandbox"
)

var allowedShells = map[string]bool{"bash": true, "zsh": true, "sh": true}

// detachGraceMs 是 detached 运行可占用串行链的时长，超时后为它换新 shell。
const detachGraceMs = 1000

// ShellRunOptions 是一次 shell 命令执行参数。
type ShellRunOptions struct {
	Cwd            string
	TimeoutMs      int
	Signal         context.Context
	OnData         func(chunk string)
	Token          any
	StdinData      *string
	OnInputRequest func(prompt InteractivePrompt, signal context.Context) (shellInputOutcome, error)
}

// ShellRunResult 是一次 shell 命令结果。
type ShellRunResult struct {
	Output         string
	ExitCode       *int
	Cwd            string
	TimedOut       bool
	Aborted        bool
	Detached       bool
	ConnectionLost bool
}

// ShellDetachHandlers 是 detach 后的输出与完成回调。
type ShellDetachHandlers struct {
	OnOutput func(chunk string)
	OnFinish func(result ShellRunResult)
}

// ShellDetachment 是 detach 的返回信息。
type ShellDetachment struct {
	OutputSoFar string
}

// ShellTransport 是远程 shell（ssh）传输契约；本地 shell 不用。
type ShellTransport interface {
	Kind() string
	Spawn(cwd string) ShellSpawnSpec
	Prepare() error
	RestartNotice(cwd string) string
	LostMessage() string
}

// ShellSpawnSpec 是传输层给出的进程启动参数。
type ShellSpawnSpec struct {
	Command  string
	Args     []string
	Cwd      string
	Env      map[string]string
	Detached *bool
}

// ShellSessionConfiguration 是宿主安装的 session 提供者返回值。
type ShellSessionConfiguration struct {
	InitialCwd string
	Transport  ShellTransport
}

var (
	shellSessionProviderMu sync.RWMutex
	shellSessionProvider   func() *ShellSessionConfiguration
)

// SetShellSessionProvider 由在别处跑 shell 的宿主（tnt ssh）安装提供者。
func SetShellSessionProvider(provider func() *ShellSessionConfiguration) {
	shellSessionProviderMu.Lock()
	shellSessionProvider = provider
	shellSessionProviderMu.Unlock()
}

func currentShellSessionProvider() func() *ShellSessionConfiguration {
	shellSessionProviderMu.RLock()
	defer shellSessionProviderMu.RUnlock()
	return shellSessionProvider
}

// shellInputOutcome 是交互提示回答结果。
type shellInputOutcome struct {
	Status string // answered | cancelled | unsupported
	Value  string
}

// SetShellCommandInputHook 注入交互回答实现（commandInput.ts 落盘后设置）。
func SetShellCommandInputHook(hook func(prompt InteractivePrompt, command string, signal context.Context) (shellInputOutcome, error)) {
}

// ShellPromptDebounceMs 复用提示检测的去抖时长。
const ShellPromptDebounceMs = PromptDebounceMs

func resolveShell() string {
	configured := os.Getenv("SHELL")
	if configured != "" && allowedShells[filepath.Base(configured)] {
		return configured
	}
	for _, candidate := range []string{"/bin/bash", "/bin/zsh", "/bin/sh"} {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return "/bin/sh"
}

func shellArguments(shell string) []string {
	switch filepath.Base(shell) {
	case "bash":
		return []string{"--noprofile", "--norc"}
	case "zsh":
		return []string{"-f"}
	}
	return nil
}

// partialMarkerLength 返回缓冲区末尾可能长成结束标记的字节数，跨块拆分的标记先保留。
func partialMarkerLength(buffer, marker string) int {
	full := "\n" + marker
	maxLen := min(len(buffer), len(full)-1)
	for length := maxLen; length > 0; length-- {
		if strings.HasSuffix(buffer, full[:length]) {
			return length
		}
	}
	return 0
}

func quotePosixValue(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

type shellStdinPipe struct {
	file *os.File
	path string
	dir  string
}

func stdinPipeBase(root string) string {
	gitPath := filepath.Join(root, ".git")
	stat, err := os.Stat(gitPath)
	if err == nil {
		if stat.IsDir() {
			return gitPath
		}
		if stat.Mode().IsRegular() {
			if data, err := os.ReadFile(gitPath); err == nil {
				for _, line := range strings.Split(string(data), "\n") {
					if strings.HasPrefix(line, "gitdir:") {
						dir := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
						if !filepath.IsAbs(dir) {
							dir = filepath.Join(root, dir)
						}
						if info, err := os.Stat(dir); err == nil && info.IsDir() {
							return dir
						}
					}
				}
			}
		}
	}
	return root
}

func createStdinPipe(root string) *shellStdinPipe {
	dir, err := os.MkdirTemp(stdinPipeBase(root), "tnt-stdin-")
	if err != nil {
		return nil
	}
	fifo := filepath.Join(dir, "stdin")
	if err := exec.Command("mkfifo", fifo).Run(); err != nil {
		_ = os.RemoveAll(dir)
		return nil
	}
	// O_RDWR 避免打开时等待写入方，读写两端都持有该 fd。
	file, err := os.OpenFile(fifo, os.O_RDWR, 0)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil
	}
	return &shellStdinPipe{file: file, path: fifo, dir: dir}
}

type shellPending struct {
	token               any
	resolve             func(ShellRunResult)
	onData              func(string)
	timer               *time.Timer
	cleanup             func()
	release             func()
	onDetachedOutput    func(string)
	onDetachedFinish    func(ShellRunResult)
	promptTimer         *time.Timer
	inputCancel         context.CancelFunc
	restartTimer        func()
	onInputRequest      func(InteractivePrompt, context.Context) (shellInputOutcome, error)
	detachedChild       *exec.Cmd
	detachTimer         *time.Timer
	marker              string
	detachedBuffer      string
	emitted             int
	detachedAppended    int
	promptCheckedLength int
	timedOut            bool
	aborted             bool
	detached            bool
	inputPending        bool
	detachedFinished    bool
}

// ShellSession 是每条会话一个的长期 POSIX shell。
type ShellSession struct {
	stdin        io.WriteCloser
	transport    ShellTransport
	child        *exec.Cmd
	pending      *shellPending
	tail         chan struct{}
	notice       *string
	stdinPipe    *shellStdinPipe
	buffer       string
	cwd          string
	Shell        string
	detachedRuns []*shellPending
	// pendingTimeoutMs 记录当前命令的超时毫秒数，用于输出到达时重置计时器。
	pendingTimeoutMs int64
	mu               sync.Mutex
	disposed         bool
	everSpawned      bool
	needsRestart     bool
	exited           bool
}

// NewShellSession 创建一个持久 shell 会话；本地模式立即启动 shell。
func NewShellSession(initialCwd string) *ShellSession {
	return NewShellSessionWithTransport(initialCwd, nil)
}

// NewShellSessionWithTransport 创建带传输层（如 ssh）的会话。
func NewShellSessionWithTransport(initialCwd string, transport ShellTransport) *ShellSession {
	session := &ShellSession{
		cwd:       initialCwd,
		transport: transport,
		Shell:     resolveShell(),
		tail:      closedChan(),
	}
	if transport == nil {
		session.ensureChild()
	}
	return session
}

func closedChan() chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

// PID 返回 shell 进程 pid；没有则为 0。
func (s *ShellSession) PID() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.child != nil && s.child.Process != nil {
		return s.child.Process.Pid
	}
	return 0
}

// Alive 报告 shell 进程是否仍在运行。
func (s *ShellSession) Alive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.child != nil && !s.exited
}

// CurrentCwd 返回 shell 上次报告的目录（本地或远端）。
func (s *ShellSession) CurrentCwd() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cwd
}

// SandboxNotice 返回无法套沙箱时的提示（与 stdout 分离，避免破坏标记协议）。
func (s *ShellSession) SandboxNotice() *string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.notice
}

func (s *ShellSession) ensureChild() *exec.Cmd {
	s.mu.Lock()
	if s.child != nil && !s.exited {
		child := s.child
		s.mu.Unlock()
		return child
	}
	shell := s.Shell
	args := shellArguments(shell)
	cwd := s.cwd
	var env []string
	detached := runtime.GOOS != "windows"
	var notice *string
	if s.transport != nil {
		spec := s.transport.Spawn(cwd)
		shell = spec.Command
		args = spec.Args
		if spec.Cwd != "" {
			cwd = spec.Cwd
		}
		for key, value := range spec.Env {
			env = append(env, key+"="+value)
		}
		if spec.Detached != nil {
			detached = *spec.Detached
		}
		notice = nil
	} else {
		policy := sandbox.SandboxPolicyFromEnv(context.Background())
		wrapped, err := sandbox.WrapWithSandbox(context.Background(), shell, args, &policy, cwd)
		if err == nil {
			s.notice = wrapped.Notice
			shell = wrapped.Command
			args = wrapped.Args
		}
		notice = s.notice
	}
	_ = notice
	if s.everSpawned && s.transport != nil && s.transport.Kind() == "ssh" {
		s.needsRestart = true
	}
	s.everSpawned = true
	_ = detached // 进程组分离在 Windows 上不可用，统一用普通子进程。
	cmd := exec.Command(shell, args...)
	cmd.Dir = cwd
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		s.mu.Unlock()
		return nil
	}
	// 自己建管道：StdoutPipe 的读端会在 Wait 返回时被关闭，进程刚退出时
	// 仍留在管道里的输出会被一起丢掉。
	stdoutRead, stdoutWrite, err := os.Pipe()
	if err != nil {
		s.mu.Unlock()
		return nil
	}
	cmd.Stdout = stdoutWrite
	cmd.Stderr = stdoutWrite
	if err := cmd.Start(); err != nil {
		_ = stdoutRead.Close()
		_ = stdoutWrite.Close()
		s.mu.Unlock()
		return nil
	}
	_ = stdoutWrite.Close()
	s.child = cmd
	s.stdin = stdin
	s.exited = false
	child := cmd
	s.mu.Unlock()

	readDone := make(chan struct{})
	go func() {
		s.readOutput(child, stdoutRead)
		_ = stdoutRead.Close()
		close(readDone)
	}()
	go func() {
		err := cmd.Wait()
		// 先等读循环排空管道，避免连接中断时丢掉已输出的最后一段内容。
		<-readDone
		s.mu.Lock()
		if s.child == child {
			s.child = nil
			s.exited = true
			pending := s.pending
			s.mu.Unlock()
			if pending != nil {
				s.failPending(fmt.Sprintf("The shell session exited before the command finished. (%v)", err))
			}
			return
		}
		s.mu.Unlock()
	}()
	return child
}

func (s *ShellSession) readOutput(child *exec.Cmd, reader io.Reader) {
	buf := make([]byte, 32*1024)
	for {
		n, err := reader.Read(buf)
		if n > 0 {
			chunk := string(buf[:n])
			// 跨读取的 UTF-8 残片不应直接丢弃；用 UTF-8 校验回退处理。
			if !utf8.ValidString(chunk) {
				chunk = strings.ToValidUTF8(chunk, "\uFFFD")
			}
			s.onChunk(child, chunk)
		}
		if err != nil {
			return
		}
	}
}

func (s *ShellSession) onChunk(child *exec.Cmd, chunk string) {
	s.mu.Lock()
	if s.child != child {
		s.mu.Unlock()
		return
	}
	pending := s.pending
	if pending == nil {
		s.mu.Unlock()
		return
	}
	if !pending.detached && !pending.inputPending && pending.timer != nil {
		pending.timer.Reset(time.Duration(s.timeoutForPendingLocked()) * time.Millisecond)
	}
	s.buffer += chunk
	markerSeq := "\n" + pending.marker
	markerIndex := strings.Index(s.buffer, markerSeq)
	if markerIndex == -1 {
		limit := len(s.buffer) - partialMarkerLength(s.buffer, pending.marker)
		s.emitOutputLocked(pending, limit)
		if !pending.detached && !pending.inputPending {
			s.schedulePromptCheckLocked(pending)
		}
		s.mu.Unlock()
		return
	}
	s.emitOutputLocked(pending, markerIndex)
	after := s.buffer[markerIndex+1+len(pending.marker):]
	newline := strings.Index(after, "\n")
	if newline == -1 {
		s.mu.Unlock()
		return
	}
	meta := strings.TrimSpace(strings.TrimPrefix(after[:newline], "\x1f"))
	rawOutput := s.buffer[:markerIndex]
	s.buffer = ""
	parts := strings.Split(meta, "\x1f")
	cwd := ""
	exitCodeStr := ""
	if len(parts) > 0 {
		cwd = parts[0]
	}
	if len(parts) > 1 {
		exitCodeStr = parts[1]
	}
	if s.needsRestart && s.transport != nil {
		rawOutput = s.transport.RestartNotice(s.cwd) + "\n" + rawOutput
		s.needsRestart = false
	}
	if cwd != "" {
		s.cwd = cwd
	}
	var exitCode *int
	if exitCodeStr != "" {
		if parsed, err := parseIntSafe(exitCodeStr); err == nil {
			exitCode = &parsed
		}
	}
	result := ShellRunResult{
		Output:   rawOutput,
		Cwd:      s.cwd,
		ExitCode: exitCode,
		TimedOut: pending.timedOut,
		Aborted:  pending.aborted,
	}
	s.mu.Unlock()
	s.settle(result)
}

func parseIntSafe(s string) (int, error) {
	var n int
	_, err := fmt.Sscanf(strings.TrimSpace(s), "%d", &n)
	return n, err
}

func (s *ShellSession) emitOutputLocked(pending *shellPending, length int) {
	if pending.detached {
		if length <= pending.detachedAppended {
			return
		}
		text := s.buffer[pending.detachedAppended:length]
		pending.detachedAppended = length
		if pending.onDetachedOutput != nil {
			pending.onDetachedOutput(text)
		}
		return
	}
	if length <= pending.emitted {
		return
	}
	text := s.buffer[pending.emitted:length]
	pending.emitted = length
	if pending.onData != nil {
		pending.onData(text)
	}
}

// CanDetach 判断当前运行能否转到后台。
func (s *ShellSession) CanDetach(token any) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	pending := s.pending
	if pending == nil || s.disposed || pending.detached || pending.inputPending {
		return false
	}
	if token != nil && pending.token != token {
		return false
	}
	return !strings.Contains(s.buffer, "\n"+pending.marker)
}

// OwnsPending 判断该 token 对应的命令是否是当前运行。
func (s *ShellSession) OwnsPending(token any) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	pending := s.pending
	if pending == nil {
		return false
	}
	return token == nil || pending.token == token
}

// Detach 把当前运行移到后台并立即返回；命令继续运行并保持串行链直到真正结束。
func (s *ShellSession) Detach(handlers ShellDetachHandlers, token any) *ShellDetachment {
	s.mu.Lock()
	if s.disposed {
		s.mu.Unlock()
		return nil
	}
	pending := s.pending
	if pending == nil || pending.detached || pending.inputPending {
		s.mu.Unlock()
		return nil
	}
	if token != nil && pending.token != token {
		s.mu.Unlock()
		return nil
	}
	if strings.Contains(s.buffer, "\n"+pending.marker) {
		s.mu.Unlock()
		return nil
	}
	s.clearPendingInputLocked(pending)
	outputSoFar := s.buffer
	pending.detached = true
	pending.detachedAppended = len(outputSoFar)
	pending.onDetachedOutput = handlers.OnOutput
	pending.onDetachedFinish = handlers.OnFinish
	if pending.timer != nil {
		pending.timer.Stop()
	}
	if pending.cleanup != nil {
		pending.cleanup()
	}
	pending.detachTimer = time.AfterFunc(time.Duration(detachGraceMs)*time.Millisecond, func() {
		s.evictDetached(pending)
	})
	resolve := pending.resolve
	s.mu.Unlock()
	if resolve != nil {
		resolve(ShellRunResult{
			Output:   outputSoFar,
			ExitCode: nil,
			Cwd:      s.CurrentCwd(),
			Detached: true,
		})
	}
	return &ShellDetachment{OutputSoFar: outputSoFar}
}

func (s *ShellSession) evictDetached(pending *shellPending) {
	s.mu.Lock()
	if pending.detachedFinished || s.pending != pending {
		s.mu.Unlock()
		return
	}
	pending.detachTimer = nil
	child := s.child
	buffer := s.buffer
	s.pending = nil
	s.buffer = ""
	s.child = nil
	if child != nil {
		pending.detachedChild = child
	}
	pending.detachedBuffer = buffer
	s.detachedRuns = append(s.detachedRuns, pending)
	release := pending.release
	s.mu.Unlock()
	if child != nil {
		go s.watchDetached(child, pending)
	} else {
		s.finishDetached(pending, ShellRunResult{
			Output:   buffer,
			Cwd:      s.CurrentCwd(),
			ExitCode: nil,
		})
	}
	if release != nil {
		release()
	}
}

func (s *ShellSession) watchDetached(child *exec.Cmd, pending *shellPending) {
	// 已由 readOutput 读取的流不再重复消费；这里依赖 onChunk 已切到 detached 状态：
	// 命令真正结束（标记到达）或进程退出时结算。
	done := make(chan struct{})
	go func() {
		_ = child.Wait()
		close(done)
	}()
	<-done
	s.mu.Lock()
	finished := pending.detachedFinished
	if !finished {
		output := pending.detachedBuffer
		pending.detachedBuffer = ""
		s.mu.Unlock()
		s.finishDetached(pending, ShellRunResult{
			Output:   output + "\n[Shell session exited before the background command finished.]",
			Cwd:      s.CurrentCwd(),
			ExitCode: nil,
		})
		return
	}
	s.mu.Unlock()
}

func (s *ShellSession) finishDetached(pending *shellPending, result ShellRunResult) {
	s.mu.Lock()
	if pending.detachedFinished {
		s.mu.Unlock()
		return
	}
	pending.detachedFinished = true
	for i, run := range s.detachedRuns {
		if run == pending {
			s.detachedRuns = append(s.detachedRuns[:i], s.detachedRuns[i+1:]...)
			break
		}
	}
	finish := pending.onDetachedFinish
	s.mu.Unlock()
	if finish != nil {
		finish(result)
	}
}

// StopDetached 停止仍由该 token 持有的后台运行。
func (s *ShellSession) StopDetached(token any) bool {
	s.mu.Lock()
	var pending *shellPending
	if s.pending != nil && s.pending.token == token {
		pending = s.pending
	} else {
		for _, run := range s.detachedRuns {
			if run.token == token {
				pending = run
				break
			}
		}
	}
	if pending == nil || !pending.detached {
		s.mu.Unlock()
		return false
	}
	pending.aborted = true
	if pending.detachTimer != nil {
		pending.detachTimer.Stop()
		pending.detachTimer = nil
	}
	if s.pending == pending {
		output := s.buffer
		s.emitOutputLocked(pending, len(output))
		s.buffer = ""
		child := s.child
		s.child = nil
		s.mu.Unlock()
		if child != nil && child.Process != nil {
			_ = child.Process.Kill()
		}
		s.settle(ShellRunResult{
			Output:   output + "\n\n[Command stopped: the background job was cancelled.]",
			Cwd:      s.CurrentCwd(),
			ExitCode: nil,
			Aborted:  true,
		})
		return true
	}
	output := pending.detachedBuffer
	s.emitDetachedOutputLocked(pending, output, len(output))
	pending.detachedBuffer = ""
	child := pending.detachedChild
	s.mu.Unlock()
	// 先结账再杀进程：否则 watchDetached 看到子进程退出会抢先报「会话已退出」的中性结果。
	s.finishDetached(pending, ShellRunResult{
		Output:   output + "\n\n[Command stopped: the background job was cancelled.]",
		Cwd:      s.CurrentCwd(),
		ExitCode: nil,
		Aborted:  true,
	})
	if child != nil && child.Process != nil {
		_ = child.Process.Kill()
	}
	return true
}

func (s *ShellSession) emitDetachedOutputLocked(pending *shellPending, buffer string, length int) {
	if pending.detachedFinished || length <= pending.detachedAppended {
		return
	}
	text := buffer[pending.detachedAppended:length]
	pending.detachedAppended = length
	if pending.onDetachedOutput != nil {
		pending.onDetachedOutput(text)
	}
}

func (s *ShellSession) schedulePromptCheckLocked(pending *shellPending) {
	if pending.onInputRequest == nil {
		return
	}
	if pending.promptTimer != nil {
		pending.promptTimer.Stop()
	}
	pending.promptTimer = time.AfterFunc(time.Duration(ShellPromptDebounceMs)*time.Millisecond, func() {
		s.handlePrompt(pending)
	})
}

func (s *ShellSession) clearPendingInputLocked(pending *shellPending) {
	if pending.promptTimer != nil {
		pending.promptTimer.Stop()
		pending.promptTimer = nil
	}
	cancel := pending.inputCancel
	pending.inputCancel = nil
	pending.inputPending = false
	if cancel != nil {
		cancel()
	}
}

func (s *ShellSession) handlePrompt(pending *shellPending) {
	s.mu.Lock()
	if s.pending != pending || pending.detached || pending.inputPending || pending.onInputRequest == nil {
		s.mu.Unlock()
		return
	}
	if strings.Contains(s.buffer, "\n"+pending.marker) || len(s.buffer) <= pending.promptCheckedLength {
		s.mu.Unlock()
		return
	}
	prompt := DetectInteractivePrompt(s.buffer)
	if prompt == nil {
		s.mu.Unlock()
		return
	}
	pending.promptCheckedLength = len(s.buffer)
	pending.inputPending = true
	if pending.timer != nil {
		pending.timer.Stop()
	}
	inputCtx, cancel := context.WithCancel(context.Background())
	pending.inputCancel = cancel
	request := pending.onInputRequest
	s.mu.Unlock()

	outcome, err := request(*prompt, inputCtx)
	if err != nil {
		outcome = shellInputOutcome{Status: "cancelled"}
	}

	s.mu.Lock()
	if s.pending != pending || pending.detached {
		s.mu.Unlock()
		cancel()
		return
	}
	pending.inputPending = false
	pending.inputCancel = nil
	if outcome.Status == "answered" {
		if !strings.Contains(s.buffer, "\n"+pending.marker) {
			s.writeToStdin(outcome.Value + "\n")
		}
		if s.pending != pending {
			s.mu.Unlock()
			return
		}
		if pending.restartTimer != nil {
			pending.restartTimer()
		}
		if len(s.buffer) > pending.promptCheckedLength {
			s.schedulePromptCheckLocked(pending)
		}
		s.mu.Unlock()
		return
	}
	output := s.buffer
	s.emitOutputLocked(pending, len(output))
	s.buffer = ""
	child := s.child
	s.child = nil
	s.mu.Unlock()
	cancel()
	if child != nil && child.Process != nil {
		_ = child.Process.Kill()
	}
	if outcome.Status == "cancelled" {
		s.settle(ShellRunResult{
			Output:   output + "\n\n[Input cancelled: the command was stopped.]",
			Cwd:      s.CurrentCwd(),
			ExitCode: nil,
			Aborted:  true,
		})
		return
	}
	s.settle(ShellRunResult{
		Output:   fmt.Sprintf("%s\n\n[Command is waiting for input at %q, but no interactive surface can answer it. Re-run with a non-interactive flag or pass the answer in the input parameter.]", output, prompt.Prompt),
		Cwd:      s.CurrentCwd(),
		ExitCode: nil,
		Aborted:  true,
	})
}

func (s *ShellSession) writeToStdin(text string) {
	if s.stdin == nil {
		return
	}
	_, _ = io.WriteString(s.stdin, text)
}

func (s *ShellSession) failPending(message string) {
	s.mu.Lock()
	pending := s.pending
	if pending == nil {
		s.buffer = ""
		s.mu.Unlock()
		return
	}
	output := s.buffer
	s.emitOutputLocked(pending, len(output))
	s.buffer = ""
	lost := s.transport != nil && s.transport.Kind() == "ssh"
	if lost {
		s.needsRestart = true
	}
	timedOut := pending.timedOut
	aborted := pending.aborted
	cwd := s.cwd
	var lostMessage string
	if lost {
		lostMessage = s.transport.LostMessage()
		if lostMessage == "" {
			lostMessage = message
		}
	}
	s.mu.Unlock()
	resultOutput := fmt.Sprintf("%s\n[Shell session ended: %s]", output, message)
	if lost {
		resultOutput = fmt.Sprintf("%s\n[%s]", output, lostMessage)
	}
	s.settle(ShellRunResult{
		Output:         resultOutput,
		Cwd:            cwd,
		ExitCode:       nil,
		TimedOut:       timedOut,
		Aborted:        aborted,
		ConnectionLost: lost,
	})
}

func (s *ShellSession) settle(result ShellRunResult) {
	s.mu.Lock()
	pending := s.pending
	if pending == nil {
		s.mu.Unlock()
		return
	}
	s.pending = nil
	if pending.timer != nil {
		pending.timer.Stop()
	}
	if pending.detachTimer != nil {
		pending.detachTimer.Stop()
		pending.detachTimer = nil
	}
	s.clearPendingInputLocked(pending)
	if pending.cleanup != nil {
		pending.cleanup()
	}
	if pending.detached {
		finish := pending.onDetachedFinish
		release := pending.release
		pending.detachedFinished = true
		s.mu.Unlock()
		if finish != nil {
			finish(result)
		}
		if release != nil {
			release()
		}
		return
	}
	resolve := pending.resolve
	release := pending.release
	s.mu.Unlock()
	if resolve != nil {
		resolve(result)
	}
	if release != nil {
		release()
	}
}

func (s *ShellSession) abortedResult() ShellRunResult {
	return ShellRunResult{
		Output:   "[Command not started: the run reached its time limit.]",
		Cwd:      s.CurrentCwd(),
		Aborted:  true,
		ExitCode: nil,
	}
}

func (s *ShellSession) closedResult() ShellRunResult {
	return ShellRunResult{
		Output:   "[Shell session closed.]",
		Cwd:      s.CurrentCwd(),
		ExitCode: nil,
	}
}

// Run 在当前会话中串行执行一条命令。
func (s *ShellSession) Run(command string, options ShellRunOptions) ShellRunResult {
	if options.Signal != nil && options.Signal.Err() != nil {
		return s.abortedResult()
	}
	s.mu.Lock()
	if s.disposed {
		s.mu.Unlock()
		return s.closedResult()
	}
	previous := s.tail
	next := make(chan struct{})
	s.tail = next
	s.mu.Unlock()

	var releaseOnce sync.Once
	releaseTail := func() {
		releaseOnce.Do(func() { close(next) })
	}
	<-previous
	if options.Signal != nil && options.Signal.Err() != nil {
		releaseTail()
		return s.abortedResult()
	}
	if s.transport != nil {
		if err := s.transport.Prepare(); err != nil {
			s.Kill()
			releaseTail()
			return ShellRunResult{
				Output:         "[" + err.Error() + "]",
				Cwd:            s.CurrentCwd(),
				ExitCode:       nil,
				ConnectionLost: true,
			}
		}
	}
	return s.runNow(command, options, releaseTail)
}

func (s *ShellSession) timeoutForPendingLocked() int64 {
	if s.pending == nil || s.pending.timer == nil {
		return 0
	}
	return s.pendingTimeoutMs
}

func (s *ShellSession) runNow(command string, options ShellRunOptions, releaseTail func()) ShellRunResult {
	child := s.ensureChild()
	if child == nil {
		releaseTail()
		return ShellRunResult{Output: "[Shell session could not start.]", Cwd: s.CurrentCwd(), ExitCode: nil}
	}
	markerBytes := make([]byte, 12)
	if _, err := rand.Read(markerBytes); err != nil {
		copy(markerBytes, []byte("tntmarker000"))
	}
	marker := "__TNT_DONE_" + hex.EncodeToString(markerBytes) + "__"
	s.mu.Lock()
	if s.stdinPipe == nil {
		s.stdinPipe = createStdinPipe(workspaceRoot())
	}
	stdinPipe := s.stdinPipe
	s.mu.Unlock()

	wrapped := fmt.Sprintf("{ %s\n} 2>&1", command)
	if stdinPipe != nil {
		wrapped += " < " + quotePosixValue(stdinPipe.path)
	}
	wrapped += fmt.Sprintf("\n__tnt_status=$?\nprintf '\\n%s%%s\\037%%s\\n' \"$PWD\" \"$__tnt_status\"\n", marker)

	done := make(chan ShellRunResult, 1)
	resolved := atomic.Bool{}
	resolve := func(result ShellRunResult) {
		if resolved.CompareAndSwap(false, true) {
			done <- result
		}
	}
	timeoutMs := options.TimeoutMs
	if timeoutMs <= 0 {
		timeoutMs = 180000
	}
	pending := &shellPending{
		marker:         marker,
		resolve:        resolve,
		onData:         options.OnData,
		token:          options.Token,
		release:        releaseTail,
		onInputRequest: options.OnInputRequest,
	}
	pending.timer = time.AfterFunc(time.Duration(timeoutMs)*time.Millisecond, func() {
		s.onTimeout(pending, options.TimeoutMs)
	})
	pending.restartTimer = func() {
		pending.timer.Reset(time.Duration(timeoutMs) * time.Millisecond)
	}
	s.mu.Lock()
	s.pending = pending
	s.pendingTimeoutMs = int64(timeoutMs)
	s.mu.Unlock()

	var cancelWatch func()
	if options.Signal != nil {
		signal := options.Signal
		stop := context.AfterFunc(signal, func() {
			s.onAbort(pending)
		})
		cancelWatch = func() { stop() }
		pending.cleanup = func() {
			if cancelWatch != nil {
				cancelWatch()
			}
		}
	}
	if stdinPipe != nil && options.StdinData != nil {
		data := *options.StdinData
		if !strings.HasSuffix(data, "\n") {
			data += "\n"
		}
		_, _ = stdinPipe.file.WriteString(data + "\n")
	}
	s.writeToStdin(wrapped)
	return <-done
}

func (s *ShellSession) onTimeout(pending *shellPending, timeoutMs int) {
	s.mu.Lock()
	if s.pending != pending {
		s.mu.Unlock()
		return
	}
	pending.timedOut = true
	output := s.buffer
	s.emitOutputLocked(pending, len(output))
	s.buffer = ""
	child := s.child
	s.child = nil
	s.mu.Unlock()
	if child != nil && child.Process != nil {
		_ = child.Process.Kill()
	}
	seconds := (timeoutMs + 500) / 1000
	if seconds < 1 {
		seconds = 1
	}
	s.settle(ShellRunResult{
		Output:   fmt.Sprintf("%s\n\n[Command timed out after %d seconds of no output]", output, seconds),
		Cwd:      s.CurrentCwd(),
		ExitCode: nil,
		TimedOut: true,
	})
}

func (s *ShellSession) onAbort(pending *shellPending) {
	s.mu.Lock()
	if s.pending != pending {
		s.mu.Unlock()
		return
	}
	pending.aborted = true
	output := s.buffer
	s.emitOutputLocked(pending, len(output))
	s.buffer = ""
	child := s.child
	s.child = nil
	s.mu.Unlock()
	if child != nil && child.Process != nil {
		_ = child.Process.Kill()
	}
	s.settle(ShellRunResult{
		Output:   output + "\n\n[Command stopped: the run reached its time limit.]",
		Cwd:      s.CurrentCwd(),
		ExitCode: nil,
		Aborted:  true,
	})
}

// Kill 终止 shell 进程并丢弃缓冲。
func (s *ShellSession) Kill() {
	s.mu.Lock()
	child := s.child
	s.child = nil
	s.buffer = ""
	s.exited = true
	s.mu.Unlock()
	if child != nil && child.Process != nil {
		_ = child.Process.Kill()
	}
}

// Dispose 关闭会话并通知所有等待中的运行；detached 运行也会收到关闭结果。
func (s *ShellSession) Dispose() {
	s.mu.Lock()
	s.disposed = true
	pending := s.pending
	output := s.buffer
	if pending != nil {
		s.emitOutputLocked(pending, len(output))
	}
	s.buffer = ""
	s.mu.Unlock()
	s.Kill()
	if pending != nil {
		timedOut := pending.timedOut
		aborted := pending.aborted
		s.settle(ShellRunResult{
			Output:   output + "\n\n[Shell session closed.]",
			Cwd:      s.CurrentCwd(),
			TimedOut: timedOut,
			Aborted:  aborted,
		})
	}
	s.mu.Lock()
	detached := append([]*shellPending(nil), s.detachedRuns...)
	s.mu.Unlock()
	for _, run := range detached {
		s.mu.Lock()
		detachedOutput := run.detachedBuffer
		s.emitDetachedOutputLocked(run, detachedOutput, len(detachedOutput))
		run.detachedBuffer = ""
		child := run.detachedChild
		s.mu.Unlock()
		if child != nil && child.Process != nil {
			_ = child.Process.Kill()
		}
		s.finishDetached(run, ShellRunResult{
			Output: detachedOutput + "\n\n[Shell session closed.]",
			Cwd:    s.CurrentCwd(),
		})
	}
	s.mu.Lock()
	pipe := s.stdinPipe
	s.stdinPipe = nil
	s.mu.Unlock()
	if pipe != nil {
		_ = pipe.file.Close()
		_ = os.RemoveAll(pipe.dir)
	}
}

var shellSessionsMu sync.Mutex
var shellSessions = map[string]*ShellSession{}

func shellSessionKey() string {
	if services, ok := engine.TryEngineServices(context.Background()); ok && services.Session != nil {
		if key := services.Session.PromptCacheKey(); key != "" {
			return key
		}
	}
	return workspaceRoot()
}

// GetShellSession 返回会话的持久 shell，首次使用时创建。
func GetShellSession() *ShellSession {
	key := shellSessionKey()
	shellSessionsMu.Lock()
	defer shellSessionsMu.Unlock()
	session := shellSessions[key]
	if session == nil {
		if provider := currentShellSessionProvider(); provider != nil {
			if configured := provider(); configured != nil {
				session = NewShellSessionWithTransport(configured.InitialCwd, configured.Transport)
			}
		}
		if session == nil {
			session = NewShellSession(workspaceRoot())
		}
		shellSessions[key] = session
	}
	return session
}

// PeekShellSession 返回已创建的会话 shell，没有则返回 nil。
func PeekShellSession() *ShellSession {
	key := shellSessionKey()
	shellSessionsMu.Lock()
	defer shellSessionsMu.Unlock()
	return shellSessions[key]
}

// ShouldUseShellSession 判断是否启用持久 shell（Windows 上不可用）。
func ShouldUseShellSession() bool {
	if os.Getenv("TNT_PERSISTENT_SHELL") == "0" {
		return false
	}
	if provider := currentShellSessionProvider(); provider != nil && provider() != nil {
		return true
	}
	return runtime.GOOS != "windows"
}

// DisposeShellSessions 关闭所有会话 shell。
func DisposeShellSessions() {
	shellSessionsMu.Lock()
	sessions := make([]*ShellSession, 0, len(shellSessions))
	for _, session := range shellSessions {
		sessions = append(sessions, session)
	}
	shellSessions = map[string]*ShellSession{}
	shellSessionsMu.Unlock()
	for _, session := range sessions {
		session.Dispose()
	}
}

// ResetShellSessionsForTests 清空测试期间的会话 shell。
func ResetShellSessionsForTests() {
	DisposeShellSessions()
}

var _ = errors.New
