// 调试适配器传输层：启动子进程或连接回环 TCP 端口，暴露同一读写接口。
//
// 来源：core/dap/transport.ts
package dap

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// DapTransport 是连接调试适配器的字节管道。
type DapTransport interface {
	Readable() io.ReadCloser
	Writable() io.WriteCloser
	// Exited 在适配器退出时收到退出码；-1 表示 null（被信号终止/未知）。
	Exited() <-chan int
	IsAlive() bool
	StderrTail() string
	Kill(signal string)
	Dispose() error
}

const (
	stderrTailBytes = 2000
	termGraceMs     = 2000
	killGraceMs     = 1000
)

func trimTail(text string) string {
	if len(text) <= stderrTailBytes {
		return text
	}
	return text[len(text)-stderrTailBytes:]
}

// KillProcessTree 结束整个进程组，避免适配器拉起的被调试进程残留。
// shortcut: 未使用 setpgid，POSIX 下先尝试 kill 负 pid，失败再 kill 单进程；Windows 用 taskkill。
func KillProcessTree(pid int, signal string) {
	if runtime.GOOS == "windows" {
		_ = exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T", "/F").Run()
		return
	}
	sig := signalNumber(signal)
	if sig != "" {
		_ = exec.Command("sh", "-c", fmt.Sprintf("kill -%s -- -%d 2>/dev/null || kill -%s %d 2>/dev/null", sig, pid, sig, pid)).Run()
		return
	}
	_ = exec.Command("sh", "-c", fmt.Sprintf("kill -- -%d 2>/dev/null || kill %d 2>/dev/null", pid, pid)).Run()
}

func signalNumber(signal string) string {
	switch signal {
	case "SIGKILL":
		return "9"
	case "SIGTERM":
		return "15"
	case "SIGINT":
		return "2"
	case "":
		return ""
	default:
		return ""
	}
}

// SpawnAdapterOptions 是启动适配器子进程的参数。
type SpawnAdapterOptions struct {
	Command string
	Args    []string
	Cwd     string
	Env     map[string]string
}

type processTransport struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    io.ReadCloser
	stderr    io.ReadCloser
	exited    chan int
	alive     atomic.Bool
	stderrMu  sync.Mutex
	stderrBuf string
	pid       int
	disposeMu sync.Once
}

// SpawnAdapter 启动 stdio 模式的调试适配器。
func SpawnAdapter(options SpawnAdapterOptions) (DapTransport, error) {
	cmd := exec.Command(options.Command, options.Args...)
	cmd.Dir = options.Cwd
	envMap := map[string]string{}
	for _, entry := range os.Environ() {
		if idx := strings.Index(entry, "="); idx >= 0 {
			envMap[entry[:idx]] = entry[idx+1:]
		}
	}
	for key, value := range options.Env {
		envMap[key] = value
	}
	// 被调试程序继承这些变量时会因终端读取而挂起
	envMap["TERM"] = "dumb"
	envMap["NO_COLOR"] = "1"
	env := make([]string, 0, len(envMap))
	for key, value := range envMap {
		env = append(env, key+"="+value)
	}
	cmd.Env = env

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	t := &processTransport{
		cmd:    cmd,
		stdin:  stdin,
		stdout: stdout,
		stderr: stderr,
		exited: make(chan int, 1),
		pid:    cmd.Process.Pid,
	}
	t.alive.Store(true)

	go func() {
		buffer := make([]byte, 4096)
		for {
			n, readErr := stderr.Read(buffer)
			if n > 0 {
				t.stderrMu.Lock()
				t.stderrBuf = trimTail(t.stderrBuf + string(buffer[:n]))
				t.stderrMu.Unlock()
			}
			if readErr != nil {
				return
			}
		}
	}()

	go func() {
		waitErr := cmd.Wait()
		t.alive.Store(false)
		code := -1
		if waitErr == nil {
			code = 0
		} else {
			var exitErr *exec.ExitError
			if errors.As(waitErr, &exitErr) {
				code = exitErr.ExitCode()
			}
		}
		t.exited <- code
		close(t.exited)
	}()

	return t, nil
}

func (t *processTransport) Readable() io.ReadCloser  { return t.stdout }
func (t *processTransport) Writable() io.WriteCloser { return t.stdin }
func (t *processTransport) Exited() <-chan int       { return t.exited }
func (t *processTransport) IsAlive() bool            { return t.alive.Load() }

func (t *processTransport) StderrTail() string {
	t.stderrMu.Lock()
	defer t.stderrMu.Unlock()
	return strings.TrimSpace(t.stderrBuf)
}

func (t *processTransport) Kill(signal string) {
	if signal == "" {
		signal = "SIGKILL"
	}
	if t.pid > 0 {
		KillProcessTree(t.pid, signal)
	}
}

func (t *processTransport) Dispose() error {
	t.disposeMu.Do(func() {
		if t.alive.Load() {
			if t.pid > 0 {
				KillProcessTree(t.pid, "SIGTERM")
			}
			graceful := false
			select {
			case <-t.exited:
				graceful = true
			case <-time.After(termGraceMs * time.Millisecond):
			}
			if !graceful && t.pid > 0 {
				KillProcessTree(t.pid, "SIGKILL")
				select {
				case <-t.exited:
				case <-time.After(killGraceMs * time.Millisecond):
				}
			}
		}
		_ = t.stdin.Close()
		_ = t.stdout.Close()
		_ = t.stderr.Close()
	})
	return nil
}

// ConnectAdapterOptions 是连接 TCP 适配器的参数。
type ConnectAdapterOptions struct {
	Host      string
	Port      int
	TimeoutMs int
}

type socketTransport struct {
	conn      net.Conn
	exited    chan int
	alive     atomic.Bool
	stderrMu  sync.Mutex
	stderrBuf string
	closeOnce sync.Once
	exitOnce  sync.Once
}

func (t *socketTransport) notifyExit() {
	t.exitOnce.Do(func() {
		t.alive.Store(false)
		t.exited <- -1
		close(t.exited)
	})
}

// ConnectAdapter 连接已监听端口的适配器。
func ConnectAdapter(options ConnectAdapterOptions) (DapTransport, error) {
	address := net.JoinHostPort(options.Host, strconv.Itoa(options.Port))
	timeout := time.Duration(options.TimeoutMs) * time.Millisecond
	if options.TimeoutMs <= 0 {
		timeout = 10 * time.Second
	}
	conn, err := net.DialTimeout("tcp", address, timeout)
	if err != nil {
		if isTimeoutErr(err) {
			return nil, fmt.Errorf(
				"Timed out connecting to DAP adapter at %s:%d after %dms",
				options.Host, options.Port, options.TimeoutMs,
			)
		}
		return nil, err
	}
	t := &socketTransport{
		conn:   conn,
		exited: make(chan int, 1),
	}
	t.alive.Store(true)
	return t, nil
}

func isTimeoutErr(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func isClosedErr(err error) bool {
	if err == nil {
		return false
	}
	text := err.Error()
	return strings.Contains(text, "use of closed network connection") || strings.Contains(text, "closed")
}

func (t *socketTransport) Readable() io.ReadCloser  { return t.conn }
func (t *socketTransport) Writable() io.WriteCloser { return t.conn }
func (t *socketTransport) Exited() <-chan int       { return t.exited }
func (t *socketTransport) IsAlive() bool            { return t.alive.Load() }

func (t *socketTransport) StderrTail() string {
	t.stderrMu.Lock()
	defer t.stderrMu.Unlock()
	return t.stderrBuf
}

func (t *socketTransport) Kill(string) {
	_ = t.conn.Close()
	t.notifyExit()
}

func (t *socketTransport) Dispose() error {
	t.closeOnce.Do(func() {
		_ = t.conn.Close()
		t.notifyExit()
	})
	return nil
}

// Delay 等待 ms 毫秒，对应 TS delay()。
func Delay(ms int) {
	if ms <= 0 {
		return
	}
	time.Sleep(time.Duration(ms) * time.Millisecond)
}

// ReservePort 向系统申请一个当前空闲的回环端口。
func ReservePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok || addr.Port == 0 {
		return 0, errors.New("no free port")
	}
	return addr.Port, nil
}
