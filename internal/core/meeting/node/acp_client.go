// Agent Client Protocol 的最小客户端：通过外部 agent 进程 stdio 传输换行分隔的 JSON-RPC 2.0。
// 能力诚实声明：文本文件读写由宿主提供（调用方做范围限制），不提供终端；
// 宿主环境不整体交出，只放行 agent 合理需要的变量外加内核自身配置的 env。
// 来源：core/meeting/node/acpClient.ts
package node

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

// AcpRpcError 是 JSON-RPC 层错误。
type AcpRpcError struct {
	Message string
	Code    int
	Data    any
}

func (e *AcpRpcError) Error() string { return e.Message }

// JSON-RPC 错误码。
const (
	JSONRPCMethodNotFound   = -32601
	JSONRPCInvalidParams    = -32602
	JSONRPCPermissionDenied = -32000
)

var envAllowlist = map[string]bool{}

func init() {
	for _, name := range []string{
		"PATH",
		"HOME",
		"USERPROFILE",
		"APPDATA",
		"LOCALAPPDATA",
		"PROGRAMDATA",
		"SYSTEMROOT",
		"WINDIR",
		"COMSPEC",
		"PATHEXT",
		"TEMP",
		"TMP",
		"TMPDIR",
		"LANG",
		"LC_ALL",
		"LC_CTYPE",
		"TERM",
		"SHELL",
		"USER",
		"LOGNAME",
		"USERNAME",
		"HOSTNAME",
		"TZ",
		"XDG_CONFIG_HOME",
		"XDG_DATA_HOME",
		"XDG_CACHE_HOME",
		"XDG_STATE_HOME",
		"NODE_EXTRA_CA_CERTS",
		"SSL_CERT_FILE",
		"SSL_CERT_DIR",
		"HTTP_PROXY",
		"HTTPS_PROXY",
		"NO_PROXY",
	} {
		envAllowlist[strings.ToUpper(name)] = true
	}
}

// BuildAgentEnv 过滤进程环境，只保留允许项，再叠加内核显式配置的 env（后者优先）。
func BuildAgentEnv(source map[string]string, explicit map[string]string) map[string]string {
	env := map[string]string{}
	for key, value := range source {
		if envAllowlist[strings.ToUpper(key)] {
			env[key] = value
		}
	}
	for key, value := range explicit {
		env[key] = value
	}
	return env
}

// AcpClientOptions 是客户端启动选项。
type AcpClientOptions struct {
	Command             string
	Args                []string
	Env                 map[string]string
	Cwd                 string
	OnNotification      func(method string, params any)
	OnRequest           func(method string, params any) (any, error)
	InitializeTimeoutMs int
	RequestTimeoutMs    int
}

type rpcResult struct {
	result any
	err    error
}

type pendingRPC struct {
	ch     chan rpcResult
	timer  *time.Timer
	method string
}

type clientExit struct {
	code    int
	hasCode bool
	signal  string
}

const maxStdoutBuffer = 8 * 1024 * 1024

// AcpClient 是一个外部 ACP agent 进程的连接。
type AcpClient struct {
	options AcpClientOptions

	mu         sync.Mutex
	writeMu    sync.Mutex
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	nextID     int
	pending    map[int]*pendingRPC
	stderrTail string
	exited     *clientExit
	exitedCh   chan struct{}
	spawnError error
}

// NewAcpClient 创建客户端（尚未启动进程）。
func NewAcpClient(options AcpClientOptions) *AcpClient {
	return &AcpClient{options: options, nextID: 1, pending: map[int]*pendingRPC{}, exitedCh: make(chan struct{})}
}

// IsRunning 报告 agent 进程是否在运行。
func (c *AcpClient) IsRunning() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cmd != nil && c.exited == nil && c.spawnError == nil
}

// Connect 启动 agent 进程并完成 initialize 握手。
func (c *AcpClient) Connect() (map[string]any, error) {
	c.mu.Lock()
	already := c.cmd != nil
	c.mu.Unlock()
	if already {
		return nil, errors.New("ACP client already connected.")
	}
	command := c.options.Command
	args := c.options.Args
	cwd := c.options.Cwd
	if runtime.GOOS == "windows" && (strings.HasSuffix(strings.ToLower(command), ".cmd") || strings.HasSuffix(strings.ToLower(command), ".bat")) {
		// 安全地启动批处理 shim 需要本客户端未实现的 cmd.exe 引号规则；宁可显式失败。
		return nil, fmt.Errorf("Kernel command %q is a Windows batch shim, which meeting members do not launch. Point the kernel at the real executable.", command)
	}

	processEnv := map[string]string{}
	for _, pair := range os.Environ() {
		if idx := strings.IndexByte(pair, '='); idx >= 0 {
			processEnv[pair[:idx]] = pair[idx+1:]
		}
	}
	envMap := BuildAgentEnv(processEnv, c.options.Env)
	envSlice := make([]string, 0, len(envMap))
	for key, value := range envMap {
		envSlice = append(envSlice, key+"="+value)
	}

	cmd := exec.Command(command, args...)
	cmd.Dir = cwd
	cmd.Env = envSlice
	stdin, stdinErr := cmd.StdinPipe()
	stdout, stdoutErr := cmd.StdoutPipe()
	stderr, stderrErr := cmd.StderrPipe()

	c.mu.Lock()
	c.cmd = cmd
	c.stdin = stdin
	c.mu.Unlock()

	if stdinErr != nil || stdoutErr != nil || stderrErr != nil {
		err := stdinErr
		if err == nil {
			err = stdoutErr
		}
		if err == nil {
			err = stderrErr
		}
		c.mu.Lock()
		c.spawnError = err
		c.mu.Unlock()
		c.failAllPending(errors.New(c.describeExit()))
	} else if err := cmd.Start(); err != nil {
		c.mu.Lock()
		c.spawnError = err
		c.mu.Unlock()
		c.failAllPending(errors.New(c.describeExit()))
	} else {
		go c.readStdout(stdout)
		go c.readStderr(stderr)
		go c.waitExit(cmd)
	}

	timeout := 120_000
	if c.options.InitializeTimeoutMs > 0 {
		timeout = c.options.InitializeTimeoutMs
	}
	result, err := c.Request("initialize", map[string]any{
		"protocolVersion": 1,
		"clientInfo":      map[string]any{"name": "tnt-meeting", "version": "1"},
		"clientCapabilities": map[string]any{
			"fs":       map[string]any{"readTextFile": true, "writeTextFile": true},
			"terminal": false,
		},
	}, &timeout)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return map[string]any{}, nil
	}
	if m, ok := result.(map[string]any); ok {
		return m, nil
	}
	return map[string]any{}, nil
}

func (c *AcpClient) waitExit(cmd *exec.Cmd) {
	_ = cmd.Wait()
	c.mu.Lock()
	exit := &clientExit{}
	if cmd.ProcessState != nil {
		exit.code = cmd.ProcessState.ExitCode()
		exit.hasCode = exit.code >= 0
	}
	c.exited = exit
	c.mu.Unlock()
	close(c.exitedCh)
	c.failAllPending(errors.New(c.describeExit()))
}

func (c *AcpClient) readStderr(reader io.Reader) {
	buf := make([]byte, 4096)
	for {
		n, err := reader.Read(buf)
		if n > 0 {
			c.mu.Lock()
			c.stderrTail += string(buf[:n])
			if len(c.stderrTail) > 4096 {
				c.stderrTail = c.stderrTail[len(c.stderrTail)-4096:]
			}
			c.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (c *AcpClient) readStdout(reader io.Reader) {
	bufReader := bufio.NewReader(reader)
	for {
		line, err := bufReader.ReadBytes('\n')
		if len(line) > maxStdoutBuffer {
			c.failAllPending(errors.New("Agent kernel sent an oversized message without a newline; closing."))
			c.Dispose()
			return
		}
		if len(line) > 0 {
			trimmed := strings.TrimSpace(string(line))
			if trimmed != "" {
				c.onLine(trimmed)
			}
		}
		if err != nil {
			return
		}
	}
}

func (c *AcpClient) describeExit() string {
	command := c.options.Command
	c.mu.Lock()
	spawnError := c.spawnError
	tail := strings.TrimSpace(c.stderrTail)
	exited := c.exited
	c.mu.Unlock()
	if spawnError != nil {
		return fmt.Sprintf("Agent kernel \"%s\" could not start: %s", command, spawnError.Error())
	}
	codeText := "?"
	if exited != nil && exited.hasCode {
		codeText = fmt.Sprintf("%d", exited.code)
	}
	signalPart := ""
	if exited != nil && exited.signal != "" {
		signalPart = ", signal " + exited.signal
	}
	suffix := "."
	if tail != "" {
		lines := strings.Split(tail, "\n")
		if len(lines) > 3 {
			lines = lines[len(lines)-3:]
		}
		suffix = ": " + strings.Join(lines, " | ")
	}
	return fmt.Sprintf("Agent kernel \"%s\" exited (code %s%s)%s", command, codeText, signalPart, suffix)
}

func asRPCID(value any) (int, bool) {
	switch v := value.(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	case int64:
		return int(v), true
	case json.Number:
		i, err := v.Int64()
		return int(i), err == nil
	}
	return 0, false
}

func (c *AcpClient) onLine(line string) {
	var message map[string]any
	if err := json.Unmarshal([]byte(line), &message); err != nil {
		// stdout 上的非 JSON 是 agent 噪声，不属于协议。
		return
	}
	id, hasID := message["id"]
	method, _ := message["method"].(string)
	params := message["params"]
	result, hasResult := message["result"]
	errorValue, hasError := message["error"]

	if method != "" && hasID && id != nil {
		go func() {
			response, err := c.options.OnRequest(method, params)
			if err == nil {
				c.send(map[string]any{"jsonrpc": "2.0", "id": id, "result": response})
				return
			}
			var rpc *AcpRpcError
			if !errors.As(err, &rpc) {
				rpc = &AcpRpcError{Message: err.Error(), Code: -32603}
			}
			errorObj := map[string]any{"code": rpc.Code, "message": rpc.Message}
			if rpc.Data != nil {
				errorObj["data"] = rpc.Data
			}
			c.send(map[string]any{"jsonrpc": "2.0", "id": id, "error": errorObj})
		}()
		return
	}
	if method != "" {
		if c.options.OnNotification != nil {
			c.options.OnNotification(method, params)
		}
		return
	}
	if numID, ok := asRPCID(id); ok {
		c.mu.Lock()
		pending, exists := c.pending[numID]
		if exists {
			delete(c.pending, numID)
		}
		c.mu.Unlock()
		if !exists {
			return
		}
		if pending.timer != nil {
			pending.timer.Stop()
		}
		if hasError && errorValue != nil {
			errorRecord, _ := errorValue.(map[string]any)
			code := -32603
			if n, ok := asRPCID(errorRecord["code"]); ok {
				code = n
			}
			messageText := "Agent returned an error."
			if s, ok := errorRecord["message"].(string); ok {
				messageText = s
			}
			pending.ch <- rpcResult{err: &AcpRpcError{Message: messageText, Code: code, Data: errorRecord["data"]}}
			return
		}
		if hasResult {
			pending.ch <- rpcResult{result: result}
		} else {
			pending.ch <- rpcResult{result: nil}
		}
	}
}

func (c *AcpClient) send(message map[string]any) {
	c.mu.Lock()
	stdin := c.stdin
	started := c.cmd != nil
	exited := c.exited != nil
	c.mu.Unlock()
	if !started || stdin == nil || exited {
		return
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return
	}
	payload = append(payload, '\n')
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, _ = stdin.Write(payload)
}

// Request 发送请求并等待响应；timeoutMs 为 nil 时使用 options.RequestTimeoutMs 或 60s，
// 指向 0 表示不设超时。
func (c *AcpClient) Request(method string, params any, timeoutMs *int) (any, error) {
	c.mu.Lock()
	if c.cmd == nil {
		c.mu.Unlock()
		return nil, errors.New("ACP client is not connected.")
	}
	if c.exited != nil || c.spawnError != nil {
		c.mu.Unlock()
		return nil, errors.New(c.describeExit())
	}
	id := c.nextID
	c.nextID++
	timeout := 60_000
	if timeoutMs != nil {
		timeout = *timeoutMs
	} else if c.options.RequestTimeoutMs > 0 {
		timeout = c.options.RequestTimeoutMs
	}
	pending := &pendingRPC{ch: make(chan rpcResult, 1), method: method}
	if timeout > 0 {
		pending.timer = time.AfterFunc(time.Duration(timeout)*time.Millisecond, func() {
			c.mu.Lock()
			_, exists := c.pending[id]
			if exists {
				delete(c.pending, id)
			}
			c.mu.Unlock()
			if exists {
				select {
				case pending.ch <- rpcResult{err: fmt.Errorf("Agent kernel did not answer %s within %dms.", method, timeout)}:
				default:
				}
			}
		})
	}
	c.pending[id] = pending
	c.mu.Unlock()

	c.send(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	result := <-pending.ch
	if pending.timer != nil {
		pending.timer.Stop()
	}
	return result.result, result.err
}

// Notify 发送通知（无响应）。
func (c *AcpClient) Notify(method string, params any) {
	c.send(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func (c *AcpClient) failAllPending(err error) {
	c.mu.Lock()
	pending := c.pending
	c.pending = map[int]*pendingRPC{}
	c.mu.Unlock()
	for _, entry := range pending {
		if entry.timer != nil {
			entry.timer.Stop()
		}
		select {
		case entry.ch <- rpcResult{err: err}:
		default:
		}
	}
}

// Dispose 终止 agent 进程（先 SIGTERM，宽限期后 SIGKILL）。
func (c *AcpClient) Dispose() {
	c.mu.Lock()
	cmd := c.cmd
	exited := c.exited
	c.mu.Unlock()
	if cmd == nil || cmd.Process == nil || exited != nil {
		return
	}
	if runtime.GOOS == "windows" {
		// Windows 不支持 SIGTERM，直接终止进程并等待退出，避免临时目录仍被占用。
		_ = cmd.Process.Kill()
	} else {
		_ = cmd.Process.Signal(syscall.SIGTERM)
	}
	select {
	case <-c.exitedCh:
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		select {
		case <-c.exitedCh:
		case <-time.After(time.Second):
		}
	}
	c.failAllPending(errors.New("Agent kernel connection closed."))
}
