// 文件说明：实现面向 ACP 智能体子进程的 JSON-RPC 2.0 客户端，负责进程启动、消息收发、请求分发与关闭清理。
package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// 协议版本、默认超时与单行最大字节数常量。
const (
	ProtocolVersion       = 1
	defaultInitTimeout    = 30 * time.Second
	defaultRequestTimeout = 10 * time.Minute
	maxLineBytes          = 16 * 1024 * 1024
)

// Options 配置 ACP 智能体进程的启动参数与回调。
type Options struct {
	Command        string
	Dir            string
	Env            []string
	AutoApprove    bool
	InitTimeout    time.Duration
	RequestTimeout time.Duration
	OnUpdate       func(Update)
}

// logSink 是 ACP 进程日志的全局接收器，桌面端启动时可通过 SetLogSink 接入日志缓冲。
var (
	logSinkMu sync.RWMutex
	logSink   func(level, line string)
)

// SetLogSink 注册 ACP 日志接收器，传入 nil 表示取消注册。
func SetLogSink(fn func(level, line string)) {
	logSinkMu.Lock()
	logSink = fn
	logSinkMu.Unlock()
}

// emitLog 将一条 ACP 日志转发给已注册的接收器，没有接收器时直接忽略。
func emitLog(level, line string) {
	logSinkMu.RLock()
	fn := logSink
	logSinkMu.RUnlock()
	if fn != nil && strings.TrimSpace(line) != "" {
		fn(level, line)
	}
}

// classifyStderrLevel 根据标准错误文本粗略判断日志级别。
func classifyStderrLevel(line string) string {
	lower := strings.ToLower(line)
	switch {
	case strings.Contains(lower, "fatal"), strings.Contains(lower, "panic"), strings.Contains(lower, " error"), strings.HasPrefix(lower, "error"):
		return "error"
	case strings.Contains(lower, "warn"):
		return "warn"
	case strings.Contains(lower, "debug"), strings.Contains(lower, "trace"):
		return "debug"
	default:
		return "info"
	}
}

// lineLogWriter 把子进程标准错误按行切分后转发给日志接收器。
type lineLogWriter struct {
	mu  sync.Mutex
	buf []byte
}

// Write 缓存写入内容，遇到换行时逐行输出，过长的单行会提前截断输出。
func (w *lineLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	for {
		idx := bytes.IndexByte(w.buf, '\n')
		if idx < 0 {
			break
		}
		line := strings.TrimRight(string(w.buf[:idx]), "\r")
		w.buf = w.buf[idx+1:]
		emitLog(classifyStderrLevel(line), "stderr: "+line)
	}
	if len(w.buf) > 64*1024 {
		line := strings.TrimRight(string(w.buf), "\r")
		w.buf = nil
		emitLog(classifyStderrLevel(line), "stderr: "+line)
	}
	return len(p), nil
}

// Flush 输出缓冲中剩余的不完整行，用于进程退出时补齐最后一条日志。
func (w *lineLogWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.buf) == 0 {
		return
	}
	line := strings.TrimRight(string(w.buf), "\r")
	w.buf = nil
	emitLog(classifyStderrLevel(line), "stderr: "+line)
}

// Update 是由 ACP 智能体发出、经归一化处理的会话更新事件。
type Update struct {
	Kind         string
	SessionID    string
	Text         string
	ToolCallID   string
	ToolName     string
	Title        string
	Status       string
	Content      any
	Permission   any
	AutoApproved bool
	OptionID     string
	// 以下字段补齐 Air ACP 的其余 session/update 判别值。
	// ModeID 对应 current_mode_update；Commands 对应 available_commands_update；
	// ConfigOptions 对应 config_option_update；AgentInfo 对应 session_info_update。
	ModeID        string
	Commands      any
	ConfigOptions any
	AgentInfo     any
	// Options 是权限请求中可供选择的确认选项（已映射为 Air 的 ConfirmationOption 结构）。
	Options []map[string]any
	// 子代理声明：SubagentID 为子会话 ID，SubagentTitle / Description 来自 subagent_update。
	SubagentID          string
	SubagentTitle       string
	SubagentDescription string
	SubagentStatus      string
}

// RPCError 表示智能体返回的 JSON-RPC 错误。
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// Error 实现 error 接口，格式化错误码与信息。
func (e *RPCError) Error() string {
	return fmt.Sprintf("acp: rpc error %d: %s", e.Code, e.Message)
}

// rpcMessage 是协议层收发的原始 JSON-RPC 消息。
type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// syncBuffer 是并发安全的字节缓冲，用于收集子进程标准错误输出。
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write 在锁保护下追加数据。
func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// String 在锁保护下返回当前缓冲内容。
func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// Client 是针对 ACP 智能体进程的按行分隔 JSON-RPC 2.0 客户端。
type Client struct {
	opts Options

	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stderr    *syncBuffer
	stderrLog *lineLogWriter

	nextID atomic.Int64

	writeMu sync.Mutex

	mu        sync.Mutex
	pending   map[int64]chan rpcMessage
	closed    bool
	waitErr   error
	terminals map[string]*terminal
	nextTerm  int

	done       chan struct{}
	finishOnce sync.Once
	waitDone   chan struct{}
	closeOnce  sync.Once
}

// Start 启动配置的 ACP 命令并开始读取其输出，返回可用的客户端。
func Start(opts Options) (*Client, error) {
	if strings.TrimSpace(opts.Command) == "" {
		return nil, errors.New("acp: empty command")
	}
	// 通过 shell 解释命令字符串，配置工作目录、环境变量与进程组。
	cmd := exec.Command("sh", "-c", opts.Command)
	if opts.Dir != "" {
		cmd.Dir = opts.Dir
	}
	if len(opts.Env) > 0 {
		cmd.Env = append(os.Environ(), opts.Env...)
	}
	setProcessGroup(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	// 初始化客户端状态，重定向标准错误并启动读取与等待协程。
	c := &Client{
		opts:      opts,
		cmd:       cmd,
		stdin:     stdin,
		stderr:    &syncBuffer{},
		pending:   map[int64]chan rpcMessage{},
		terminals: map[string]*terminal{},
		done:      make(chan struct{}),
		waitDone:  make(chan struct{}),
	}
	c.stderrLog = &lineLogWriter{}
	cmd.Stderr = io.MultiWriter(c.stderr, c.stderrLog)
	emitLog("info", fmt.Sprintf("acp process starting: %s", opts.Command))
	if err := cmd.Start(); err != nil {
		emitLog("error", fmt.Sprintf("acp process start failed: %v", err))
		return nil, err
	}
	emitLog("info", fmt.Sprintf("acp process started pid=%d", cmd.Process.Pid))
	go c.readLoop(stdout)
	go c.waitLoop()
	return c, nil
}

// readLoop 持续按行读取智能体输出并处理 JSON-RPC 消息，读取失败时结束客户端。
func (c *Client) readLoop(stdout io.Reader) {
	reader := bufio.NewReaderSize(stdout, 64*1024)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			c.handleLine(bytes.TrimSpace(line))
		}
		if err != nil {
			c.finish()
			return
		}
	}
}

// waitLoop 等待子进程退出并记录退出错误，随后结束客户端。
func (c *Client) waitLoop() {
	err := c.cmd.Wait()
	c.stderrLog.Flush()
	code := -1
	if c.cmd.ProcessState != nil {
		code = c.cmd.ProcessState.ExitCode()
	}
	switch {
	case err == nil:
		emitLog("info", "acp process exited code=0")
	case code >= 0:
		emitLog("warn", fmt.Sprintf("acp process exited code=%d", code))
	default:
		emitLog("error", fmt.Sprintf("acp process exited: %v", err))
	}
	c.mu.Lock()
	c.waitErr = err
	c.mu.Unlock()
	close(c.waitDone)
	c.finish()
}

// finish 将客户端标记为已关闭并清空等待中的请求，幂等安全。
func (c *Client) finish() {
	c.finishOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		c.pending = map[int64]chan rpcMessage{}
		c.mu.Unlock()
		close(c.done)
	})
}

// handleLine 解析一行消息：请求交给后台处理，通知直接分发，响应则唤醒等待中的调用方。
func (c *Client) handleLine(line []byte) {
	if len(line) == 0 {
		return
	}
	var msg rpcMessage
	if err := json.Unmarshal(line, &msg); err != nil {
		return
	}
	if msg.Method != "" {
		if len(msg.ID) > 0 && string(msg.ID) != "null" {
			go c.handleRequest(msg)
		} else {
			c.handleNotification(msg.Method, msg.Params)
		}
		return
	}
	if len(msg.ID) == 0 {
		return
	}
	var id int64
	if err := json.Unmarshal(msg.ID, &id); err != nil {
		return
	}
	c.mu.Lock()
	ch := c.pending[id]
	delete(c.pending, id)
	c.mu.Unlock()
	if ch != nil {
		select {
		case ch <- msg:
		default:
		}
	}
}

// handleRequest 分发智能体发来的请求并写回对应的成功或错误响应。
func (c *Client) handleRequest(msg rpcMessage) {
	result, rpcErr := c.dispatchRequest(msg.Method, msg.Params)
	resp := map[string]any{"jsonrpc": "2.0", "id": msg.ID}
	if rpcErr != nil {
		resp["error"] = rpcErr
	} else {
		if result == nil {
			result = map[string]any{}
		}
		resp["result"] = result
	}
	b, err := json.Marshal(resp)
	if err != nil {
		return
	}
	_ = c.writeLine(b)
}

// dispatchRequest 按方法名路由智能体请求，未识别的方法返回方法不存在错误。
func (c *Client) dispatchRequest(method string, params json.RawMessage) (any, *RPCError) {
	switch method {
	case "session/request_permission":
		return c.handlePermission(params)
	case "fs/read_text_file":
		return c.handleReadTextFile(params)
	case "fs/write_text_file":
		return c.handleWriteTextFile(params)
	case "terminal/create":
		return c.handleTerminalCreate(params)
	case "terminal/output":
		return c.handleTerminalOutput(params)
	case "terminal/wait_for_exit":
		return c.handleTerminalWait(params)
	case "terminal/kill":
		return c.handleTerminalKill(params)
	case "terminal/release":
		return c.handleTerminalRelease(params)
	default:
		return nil, &RPCError{Code: -32601, Message: "method not found: " + method}
	}
}

// handleNotification 处理智能体发来的通知，目前仅关注会话更新。
func (c *Client) handleNotification(method string, params json.RawMessage) {
	switch method {
	case "session/update":
		c.handleSessionUpdate(params)
	}
}

// writeLine 在锁保护下向子进程标准输入写入一行 JSON，客户端关闭时返回错误。
func (c *Client) writeLine(b []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return errors.New("acp: process closed")
	}
	b = append(b, '\n')
	_, err := c.stdin.Write(b)
	return err
}

// writeRequest 构造并发送一条带 ID 的 JSON-RPC 请求。
func (c *Client) writeRequest(id int64, method string, params any) error {
	payload := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
	}
	if params != nil {
		payload["params"] = params
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return c.writeLine(b)
}

// Notify 发送一条不带 ID、无需响应的 JSON-RPC 通知。
func (c *Client) Notify(method string, params any) error {
	payload := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		payload["params"] = params
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return c.writeLine(b)
}

// Request 发送 JSON-RPC 请求并等待响应，支持上下文取消与客户端关闭处理。
func (c *Client) Request(ctx context.Context, method string, params any, result any) error {
	// 分配自增 ID 并登记响应通道。
	id := c.nextID.Add(1)
	ch := make(chan rpcMessage, 1)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return c.exitError()
	}
	c.pending[id] = ch
	c.mu.Unlock()

	if err := c.writeRequest(id, method, params); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		closed := c.closed
		c.mu.Unlock()
		// 进程已退出时改用带标准错误的退出错误，便于定位智能体启动失败的原因。
		// 子进程可能刚退出而写管道先报 broken pipe，等一小会退出信号再决定是否返回原始写错误。
		if closed {
			return c.exitError()
		}
		select {
		case <-c.done:
			return c.exitError()
		case <-time.After(200 * time.Millisecond):
		}
		return err
	}

	// 等待响应、上下文取消或客户端关闭三者之一；收到响应时根据结果或错误返回。
	select {
	case msg := <-ch:
		if msg.Error != nil {
			emitLog("error", fmt.Sprintf("acp rpc %s failed: %v", method, msg.Error))
			return msg.Error
		}
		if result != nil && len(msg.Result) > 0 {
			if err := json.Unmarshal(msg.Result, result); err != nil {
				return fmt.Errorf("acp: decode %s result: %w", method, err)
			}
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return ctx.Err()
	case <-c.done:
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return c.exitError()
	}
}

// exitError 根据子进程退出状态与标准错误内容构造可读的退出错误。
func (c *Client) exitError() error {
	select {
	case <-c.waitDone:
	case <-time.After(200 * time.Millisecond):
	}
	c.mu.Lock()
	err := c.waitErr
	c.mu.Unlock()
	msg := strings.TrimSpace(c.stderr.String())
	if msg != "" {
		return fmt.Errorf("acp: agent exited: %s", msg)
	}
	if err != nil {
		return fmt.Errorf("acp: agent exited: %w", err)
	}
	return errors.New("acp: agent exited")
}

// Close 终止智能体进程及其启动的所有终端，并等待进程退出。
func (c *Client) Close() {
	c.closeOnce.Do(func() {
		c.terminateTerminals()
		c.terminate()
		_ = c.stdin.Close()
		select {
		case <-c.waitDone:
		case <-time.After(2 * time.Second):
		}
	})
}

// terminate 终止智能体所在进程组。
func (c *Client) terminate() {
	if c.cmd == nil || c.cmd.Process == nil {
		return
	}
	killProcessGroup(c.cmd)
}
