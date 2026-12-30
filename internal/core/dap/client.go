// DAP 客户端：请求/响应关联、事件分发、适配器反向请求与连接失败传播。
//
// 来源：core/dap/client.go
package dap

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"
)

// DefaultRequestTimeoutMs 是请求默认超时。
const DefaultRequestTimeoutMs = 30_000

const writeTimeoutMs = 10_000

// DapRequestError 是带命令名的 DAP 请求失败。
type DapRequestError struct {
	Command string
	Message string
}

func (e *DapRequestError) Error() string { return e.Message }

func newDapRequestError(command, message string) *DapRequestError {
	return &DapRequestError{Command: command, Message: message}
}

// DapRequestOptions 是请求/事件等待的可选参数；TS 的 AbortSignal 在 Go 用 Context。
type DapRequestOptions struct {
	TimeoutMs int
	Context   context.Context
}

// DapClientOptions 是构造 DapClient 的参数。
type DapClientOptions struct {
	Name      string
	Cwd       string
	Transport DapTransport
}

type rawResult struct {
	body json.RawMessage
	err  error
}

type pendingRequest struct {
	command string
	ch      chan rawResult
	mu      sync.Mutex
	settled bool
}

func (p *pendingRequest) settle(body json.RawMessage, err error) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.settled {
		return false
	}
	p.settled = true
	p.ch <- rawResult{body: body, err: err}
	return true
}

// DapClient 是一个 DAP 连接。
type DapClient struct {
	Name string
	Cwd  string

	transport DapTransport

	mu                  sync.Mutex
	seq                 int
	pending             map[int]*pendingRequest
	eventHandlers       map[string]map[int]func(json.RawMessage)
	reverseHandlers     map[string]func(json.RawMessage) (any, error)
	connErrListeners    map[int]func(error)
	disconnectListeners map[int]func(error)
	nextListenerID      int
	connectionError     error
	disposed            bool
	lastActivity        int64
	capabilities        DapCapabilities
}

// NewDapClient 创建客户端并开始读取适配器输出。
func NewDapClient(options DapClientOptions) *DapClient {
	client := &DapClient{
		Name:                options.Name,
		Cwd:                 options.Cwd,
		transport:           options.Transport,
		pending:             map[int]*pendingRequest{},
		eventHandlers:       map[string]map[int]func(json.RawMessage){},
		reverseHandlers:     map[string]func(json.RawMessage) (any, error){},
		connErrListeners:    map[int]func(error){},
		disconnectListeners: map[int]func(error){},
		lastActivity:        time.Now().UnixMilli(),
	}
	client.startReading()
	go func() {
		code, ok := <-options.Transport.Exited()
		if !ok {
			client.onExit(-1)
			return
		}
		client.onExit(code)
	}()
	return client
}

// DapSpawnOptions 是 SpawnDapClient 的参数。
type DapSpawnOptions struct {
	Name    string
	Command string
	Args    []string
	Cwd     string
	Env     map[string]string
}

// SpawnDapClient 启动适配器子进程并建立客户端。
func SpawnDapClient(options DapSpawnOptions) (*DapClient, error) {
	transport, err := SpawnAdapter(SpawnAdapterOptions{
		Command: options.Command,
		Args:    options.Args,
		Cwd:     options.Cwd,
		Env:     options.Env,
	})
	if err != nil {
		return nil, err
	}
	return NewDapClient(DapClientOptions{Name: options.Name, Cwd: options.Cwd, Transport: transport}), nil
}

// DapClientConnectOptions 是 ConnectDapClient 的参数。
type DapClientConnectOptions struct {
	Name      string
	Cwd       string
	Host      string
	Port      int
	TimeoutMs int
	Transport DapTransport
}

// ConnectDapClient 连接 TCP 模式的适配器（或复用已建好的 transport）。
func ConnectDapClient(options DapClientConnectOptions) (*DapClient, error) {
	transport := options.Transport
	if transport == nil {
		timeout := options.TimeoutMs
		if timeout == 0 {
			timeout = 10_000
		}
		var err error
		transport, err = ConnectAdapter(ConnectAdapterOptions{
			Host:      options.Host,
			Port:      options.Port,
			TimeoutMs: timeout,
		})
		if err != nil {
			return nil, err
		}
	}
	return NewDapClient(DapClientOptions{Name: options.Name, Cwd: options.Cwd, Transport: transport}), nil
}

// Capabilities 返回最近一次 initialize 的能力。
func (c *DapClient) Capabilities() DapCapabilities {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.capabilities
}

// LastActivity 返回最近一次读写活动时间（毫秒）。
func (c *DapClient) LastActivity() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastActivity
}

// ConnectionError 返回连接失败原因；正常时为 nil。
func (c *DapClient) ConnectionError() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.connectionError
}

// IsAlive 报告客户端与适配器是否仍可用。
func (c *DapClient) IsAlive() bool {
	c.mu.Lock()
	disposed := c.disposed
	c.mu.Unlock()
	return !disposed && c.transport.IsAlive()
}

// Initialize 发送 initialize 并缓存能力。
func (c *DapClient) Initialize(ctx context.Context, args map[string]any, options *DapRequestOptions) (DapCapabilities, error) {
	opts := mergeRequestOptions(options, ctx)
	body, err := c.SendRequest("initialize", args, opts)
	if err != nil {
		return DapCapabilities{}, err
	}
	var capabilities DapCapabilities
	if len(body) > 0 {
		_ = json.Unmarshal(body, &capabilities)
	}
	c.mu.Lock()
	c.capabilities = capabilities
	c.mu.Unlock()
	return capabilities, nil
}

func mergeRequestOptions(options *DapRequestOptions, ctx context.Context) *DapRequestOptions {
	merged := &DapRequestOptions{}
	if options != nil {
		*merged = *options
	}
	if merged.Context == nil {
		merged.Context = ctx
	}
	return merged
}

// OnEvent 订阅事件，返回取消订阅函数。
func (c *DapClient) OnEvent(event string, handler func(json.RawMessage)) func() {
	c.mu.Lock()
	handlers, ok := c.eventHandlers[event]
	if !ok {
		handlers = map[int]func(json.RawMessage){}
		c.eventHandlers[event] = handlers
	}
	c.nextListenerID++
	id := c.nextListenerID
	handlers[id] = handler
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		if current, ok := c.eventHandlers[event]; ok {
			delete(current, id)
			if len(current) == 0 {
				delete(c.eventHandlers, event)
			}
		}
		c.mu.Unlock()
	}
}

// OnReverseRequest 注册适配器发来的请求处理器。
func (c *DapClient) OnReverseRequest(command string, handler func(json.RawMessage) (any, error)) {
	c.mu.Lock()
	c.reverseHandlers[command] = handler
	c.mu.Unlock()
}

// OnDisconnect 在适配器断开时触发一次；已经断开则立即触发。
func (c *DapClient) OnDisconnect(handler func(error)) func() {
	c.mu.Lock()
	if c.connectionError != nil {
		err := c.connectionError
		c.mu.Unlock()
		handler(err)
		return func() {}
	}
	c.nextListenerID++
	id := c.nextListenerID
	c.disconnectListeners[id] = handler
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		delete(c.disconnectListeners, id)
		c.mu.Unlock()
	}
}

func (c *DapClient) nextSeq() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	return c.seq
}

// DapRequestResult 是异步请求的结果。
type DapRequestResult struct {
	Body json.RawMessage
	Err  error
}

func (c *DapClient) beginRequest(command string, args any, options *DapRequestOptions) (*pendingRequest, int, context.Context, error) {
	c.mu.Lock()
	if c.disposed {
		c.mu.Unlock()
		return nil, 0, nil, fmt.Errorf("DAP adapter %s is not running", c.Name)
	}
	c.mu.Unlock()

	seq := c.nextSeq()
	message := map[string]any{"seq": seq, "type": "request", "command": command}
	if args != nil {
		message["arguments"] = args
	}
	timeoutMs := DefaultRequestTimeoutMs
	var ctx context.Context
	if options != nil {
		if options.TimeoutMs > 0 {
			timeoutMs = options.TimeoutMs
		}
		ctx = options.Context
	}
	if ctx == nil {
		ctx = context.Background()
	}

	pending := &pendingRequest{command: command, ch: make(chan rawResult, 1)}
	c.mu.Lock()
	c.pending[seq] = pending
	c.lastActivity = time.Now().UnixMilli()
	c.mu.Unlock()

	// 同步写出以保证请求顺序；writeMessage 内部带写超时
	if err := c.writeMessage(message); err != nil {
		var reqErr *DapRequestError
		if errors.As(err, &reqErr) {
			c.resolvePending(seq, nil, reqErr)
			return nil, 0, nil, reqErr
		}
		wrapped := newDapRequestError(command, err.Error())
		c.resolvePending(seq, nil, wrapped)
		return nil, 0, nil, wrapped
	}
	return pending, timeoutMs, ctx, nil
}

func (c *DapClient) awaitPending(command string, pending *pendingRequest, timeoutMs int, ctx context.Context) (json.RawMessage, error) {
	timer := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
	defer timer.Stop()
	select {
	case result := <-pending.ch:
		return result.body, result.err
	case <-timer.C:
		timeoutErr := newDapRequestError(command, fmt.Sprintf("DAP request %s timed out after %dms", command, timeoutMs))
		if pending.settle(nil, timeoutErr) {
			return nil, timeoutErr
		}
		result := <-pending.ch
		return result.body, result.err
	case <-ctx.Done():
		abortErr := abortReason(ctx, fmt.Sprintf("DAP request %s aborted", command))
		if pending.settle(nil, abortErr) {
			return nil, abortErr
		}
		result := <-pending.ch
		return result.body, result.err
	}
}

// SendRequest 发送请求并等待对应响应体。
func (c *DapClient) SendRequest(command string, args any, options *DapRequestOptions) (json.RawMessage, error) {
	pending, timeoutMs, ctx, err := c.beginRequest(command, args, options)
	if err != nil {
		return nil, err
	}
	return c.awaitPending(command, pending, timeoutMs, ctx)
}

// SendRequestAsync 同步写出请求后立即返回结果通道，适合需要先发请求再发后续请求的场景。
func (c *DapClient) SendRequestAsync(command string, args any, options *DapRequestOptions) <-chan DapRequestResult {
	resultCh := make(chan DapRequestResult, 1)
	pending, timeoutMs, ctx, err := c.beginRequest(command, args, options)
	if err != nil {
		resultCh <- DapRequestResult{Err: err}
		return resultCh
	}
	go func() {
		body, waitErr := c.awaitPending(command, pending, timeoutMs, ctx)
		resultCh <- DapRequestResult{Body: body, Err: waitErr}
	}()
	return resultCh
}

func abortReason(ctx context.Context, fallback string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return errors.New(fallback)
}

func (c *DapClient) resolvePending(seq int, body json.RawMessage, err error) bool {
	c.mu.Lock()
	pending, ok := c.pending[seq]
	if ok {
		delete(c.pending, seq)
	}
	c.mu.Unlock()
	if !ok {
		return false
	}
	return pending.settle(body, err)
}

// WaitForEvent 等待下一个满足 predicate 的事件体；超时或连接关闭时返回错误。
func (c *DapClient) WaitForEvent(event string, predicate func(json.RawMessage) bool, options *DapRequestOptions) (json.RawMessage, error) {
	timeoutMs := DefaultRequestTimeoutMs
	var ctx context.Context
	if options != nil {
		if options.TimeoutMs > 0 {
			timeoutMs = options.TimeoutMs
		}
		ctx = options.Context
	}
	if ctx == nil {
		ctx = context.Background()
	}

	resultCh := make(chan rawResult, 1)
	var once sync.Once
	var unsubscribe func()
	var unregisterClose func()

	finish := func(body json.RawMessage, err error) {
		once.Do(func() {
			if unsubscribe != nil {
				unsubscribe()
			}
			if unregisterClose != nil {
				unregisterClose()
			}
			resultCh <- rawResult{body: body, err: err}
		})
	}

	unsubscribe = c.OnEvent(event, func(body json.RawMessage) {
		if predicate != nil && !predicate(body) {
			return
		}
		finish(body, nil)
	})

	c.mu.Lock()
	if c.connectionError != nil {
		err := c.connectionError
		c.mu.Unlock()
		finish(nil, err)
		return waitResult(resultCh)
	}
	c.nextListenerID++
	closeID := c.nextListenerID
	c.connErrListeners[closeID] = func(err error) { finish(nil, err) }
	c.mu.Unlock()
	unregisterClose = func() {
		c.mu.Lock()
		delete(c.connErrListeners, closeID)
		c.mu.Unlock()
	}

	timer := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
	defer timer.Stop()
	select {
	case result := <-resultCh:
		return result.body, result.err
	case <-timer.C:
		finish(nil, newDapRequestError(event, fmt.Sprintf("DAP event %s timed out after %dms", event, timeoutMs)))
		return waitResult(resultCh)
	case <-ctx.Done():
		finish(nil, abortReason(ctx, fmt.Sprintf("DAP event %s aborted", event)))
		return waitResult(resultCh)
	}
}

func waitResult(ch chan rawResult) (json.RawMessage, error) {
	result := <-ch
	return result.body, result.err
}

// Dispose 关闭客户端并释放适配器。
func (c *DapClient) Dispose() error {
	c.mu.Lock()
	if c.disposed {
		c.mu.Unlock()
		return nil
	}
	c.disposed = true
	c.mu.Unlock()
	c.failConnection(fmt.Errorf("DAP adapter %s disposed", c.Name))
	return c.transport.Dispose()
}

func (c *DapClient) writeMessage(message any) error {
	frame, err := EncodeDapMessage(message)
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		writable := c.transport.Writable()
		_, writeErr := writable.Write(frame)
		done <- writeErr
	}()
	select {
	case writeErr := <-done:
		if writeErr != nil {
			c.failConnection(fmt.Errorf("DAP adapter %s write failed: %s", c.Name, writeErr.Error()))
			return writeErr
		}
		return nil
	case <-time.After(writeTimeoutMs * time.Millisecond):
		err := fmt.Errorf("DAP adapter %s write timed out after %dms", c.Name, writeTimeoutMs)
		return err
	}
}

func (c *DapClient) startReading() {
	readable := c.transport.Readable()
	go func() {
		framer := NewDapFramer()
		reader := bufio.NewReader(readable)
		buffer := make([]byte, 32*1024)
		for {
			n, readErr := reader.Read(buffer)
			if n > 0 {
				c.mu.Lock()
				c.lastActivity = time.Now().UnixMilli()
				c.mu.Unlock()
				framer.Push(buffer[:n])
				for {
					text, ok := framer.Next()
					if !ok {
						break
					}
					c.handleMessage(text)
				}
			}
			if readErr != nil {
				stderr := c.transport.StderrTail()
				if readErr != io.EOF {
					c.failConnection(fmt.Errorf("DAP adapter %s connection error: %s", c.Name, readErr.Error()))
				} else if stderr != "" {
					c.failConnection(fmt.Errorf("DAP adapter %s closed (%s)", c.Name, stderr))
				} else {
					c.failConnection(fmt.Errorf("DAP adapter %s closed its output", c.Name))
				}
				return
			}
		}
	}()
}

type incomingMessage struct {
	Seq        int             `json:"seq"`
	Type       string          `json:"type"`
	RequestSeq int             `json:"request_seq"`
	Success    bool            `json:"success"`
	Command    string          `json:"command"`
	Message    string          `json:"message"`
	Event      string          `json:"event"`
	Body       json.RawMessage `json:"body"`
	Arguments  json.RawMessage `json:"arguments"`
}

func (c *DapClient) handleMessage(text string) {
	var message incomingMessage
	if err := json.Unmarshal([]byte(text), &message); err != nil {
		return
	}
	switch message.Type {
	case "response":
		c.handleResponse(message)
	case "event":
		c.dispatchEvent(message)
	case "request":
		go func() {
			_ = c.handleReverseRequest(message)
		}()
	}
}

func (c *DapClient) handleResponse(message incomingMessage) {
	c.mu.Lock()
	pending, ok := c.pending[message.RequestSeq]
	if ok {
		delete(c.pending, message.RequestSeq)
	}
	c.mu.Unlock()
	if !ok {
		return
	}
	if message.Success {
		pending.settle(message.Body, nil)
		return
	}
	errMsg := message.Message
	if errMsg == "" {
		errMsg = fmt.Sprintf("DAP request %s failed", pending.command)
	}
	pending.settle(nil, newDapRequestError(pending.command, errMsg))
}

func (c *DapClient) dispatchEvent(message incomingMessage) {
	c.mu.Lock()
	handlerMap := c.eventHandlers[message.Event]
	handlers := make([]func(json.RawMessage), 0, len(handlerMap))
	for _, handler := range handlerMap {
		handlers = append(handlers, handler)
	}
	c.mu.Unlock()
	for _, handler := range handlers {
		func() {
			defer func() { _ = recover() }()
			handler(message.Body)
		}()
	}
}

func (c *DapClient) handleReverseRequest(message incomingMessage) error {
	c.mu.Lock()
	handler := c.reverseHandlers[message.Command]
	c.mu.Unlock()
	var body any
	success := true
	var errorMessage string
	if handler == nil {
		success = false
		errorMessage = fmt.Sprintf("Unsupported DAP request: %s", message.Command)
	} else {
		result, err := handler(message.Arguments)
		if err != nil {
			success = false
			errorMessage = err.Error()
		} else {
			body = result
		}
	}
	response := DapResponseMessage{
		Seq:        c.nextSeq(),
		Type:       "response",
		RequestSeq: message.Seq,
		Success:    success,
		Command:    message.Command,
		Message:    errorMessage,
	}
	if body != nil {
		raw, err := json.Marshal(body)
		if err == nil {
			response.Body = raw
		}
	}
	return c.writeMessage(response)
}

func (c *DapClient) onExit(code int) {
	c.mu.Lock()
	if c.connectionError != nil {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	stderr := c.transport.StderrTail()
	detail := ""
	if stderr != "" {
		detail = ": " + stderr
	}
	exitText := "exited"
	if code >= 0 {
		exitText = fmt.Sprintf("exited (code %d)", code)
	}
	c.failConnection(fmt.Errorf("DAP adapter %s %s%s", c.Name, exitText, detail))
}

func (c *DapClient) failConnection(err error) {
	c.mu.Lock()
	if c.connectionError == nil {
		c.connectionError = err
	}
	connectionErr := c.connectionError
	pendingList := make([]*pendingRequest, 0, len(c.pending))
	for seq, pending := range c.pending {
		pendingList = append(pendingList, pending)
		delete(c.pending, seq)
	}
	connListeners := make([]func(error), 0, len(c.connErrListeners))
	for id, listener := range c.connErrListeners {
		connListeners = append(connListeners, listener)
		delete(c.connErrListeners, id)
	}
	disconnectListeners := make([]func(error), 0, len(c.disconnectListeners))
	for id, listener := range c.disconnectListeners {
		disconnectListeners = append(disconnectListeners, listener)
		delete(c.disconnectListeners, id)
	}
	c.mu.Unlock()

	for _, pending := range pendingList {
		pending.settle(nil, newDapRequestError(pending.command, connectionErr.Error()))
	}
	for _, listener := range connListeners {
		func() {
			defer func() { _ = recover() }()
			listener(connectionErr)
		}()
	}
	for _, listener := range disconnectListeners {
		func() {
			defer func() { _ = recover() }()
			listener(connectionErr)
		}()
	}
}
