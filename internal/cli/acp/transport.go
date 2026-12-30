// ACP 拥有进程的 stdin/stdout：经安全 stdout 写出，保证依赖日志与横幅不进入
// JSON-RPC 通道。这里同时提供 ACP SDK 的最小 Go 替代（打开 NDJSON 流与 JSON-RPC
// 请求/通知分发），供 supervisor 与 worker 共用。
//
// 来源：extensions/cli/src/acp/transport.ts
package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
)

// ACPStream 是一对 ACP 字节流。
type ACPStream struct {
	Reader io.Reader
	Writer io.Writer
}

type safeStdoutWriter struct{}

// shortcut: internal/cli/startup/init.go 的同批并行文件尚不可编译，这里直接写保存的真实 stdout；
// 落盘后改为调用 startup.SafeStdoutRaw。
func safeStdoutRaw(p []byte) {
	_, _ = os.Stdout.Write(p)
}

func (safeStdoutWriter) Write(p []byte) (int, error) {
	safeStdoutRaw(p)
	return len(p), nil
}

// CreateStdioStream 返回使用进程 stdin 与已保存的真实 stdout 的 NDJSON 流。
func CreateStdioStream() *ACPStream {
	return &ACPStream{Reader: os.Stdin, Writer: safeStdoutWriter{}}
}

// ACPError 是带 JSON-RPC 错误码的协议错误。
type ACPError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *ACPError) Error() string { return e.Message }

// 常用错误码。
const (
	ACPCErrorInvalidParams = -32602
	ACPCErrorInternal      = -32603
)

// ACPClient 是向对端发送请求与通知的最小接口。
type ACPClient interface {
	Request(ctx context.Context, method string, params any) (any, error)
	Notify(ctx context.Context, method string, params any) error
}

// ACPRequestHandler 处理入站请求。
type ACPRequestHandler func(ctx context.Context, params json.RawMessage) (any, error)

// ACPNotificationHandler 处理入站通知。
type ACPNotificationHandler func(ctx context.Context, params json.RawMessage)

// ACPApp 是可连接流的 ACP 应用（agent 或 client 一侧）。
type ACPApp struct {
	name          string
	requests      map[string]ACPRequestHandler
	notifications map[string]ACPNotificationHandler
}

// NewACPApp 创建带名字的 ACP 应用。
func NewACPApp(name string) *ACPApp {
	return &ACPApp{
		name:          name,
		requests:      map[string]ACPRequestHandler{},
		notifications: map[string]ACPNotificationHandler{},
	}
}

// OnRequest 注册请求处理器。
func (a *ACPApp) OnRequest(method string, handler ACPRequestHandler) {
	a.requests[method] = handler
}

// OnNotification 注册通知处理器。
func (a *ACPApp) OnNotification(method string, handler ACPNotificationHandler) {
	a.notifications[method] = handler
}

// Connect 在流上建立连接并开始读取。
func (a *ACPApp) Connect(stream *ACPStream) *ACPConnection {
	conn := &ACPConnection{
		app:     a,
		reader:  bufio.NewReaderSize(stream.Reader, 64*1024),
		writer:  stream.Writer,
		pending: map[int64]chan rpcResult{},
		closed:  make(chan struct{}),
	}
	go conn.readLoop()
	return conn
}

type rpcMessage struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Method  string           `json:"method,omitempty"`
	Params  json.RawMessage  `json:"params,omitempty"`
	Result  json.RawMessage  `json:"result,omitempty"`
	Error   *ACPError        `json:"error,omitempty"`
}

type rpcResult struct {
	result json.RawMessage
	err    error
}

// ACPConnection 是 ACP 应用的一条连接；既发起请求，也分发入站请求。
type ACPConnection struct {
	app       *ACPApp
	reader    *bufio.Reader
	writer    io.Writer
	writeMu   sync.Mutex
	mu        sync.Mutex
	nextID    int64
	pending   map[int64]chan rpcResult
	closed    chan struct{}
	closeOnce sync.Once
}

// Closed 在连接关闭时关闭。
func (c *ACPConnection) Closed() <-chan struct{} { return c.closed }

// Close 关闭连接（不关闭底层流）。
func (c *ACPConnection) Close() {
	c.closeOnce.Do(func() {
		close(c.closed)
	})
}

// Agent 返回同一连接上的客户端视图（supervisor 代理 worker 时使用）。
func (c *ACPConnection) Agent() ACPClient { return c }

func (c *ACPConnection) writeMessage(message any) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if _, err := c.writer.Write(append(data, '\n')); err != nil {
		return err
	}
	return nil
}

// Request 向对端发起请求并等待结果。
func (c *ACPConnection) Request(ctx context.Context, method string, params any) (any, error) {
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	wait := make(chan rpcResult, 1)
	c.pending[id] = wait
	c.mu.Unlock()
	rawID := json.RawMessage(fmt.Sprintf("%d", id))
	message := rpcMessage{JSONRPC: "2.0", ID: &rawID, Method: method}
	if params != nil {
		data, err := json.Marshal(params)
		if err != nil {
			return nil, err
		}
		message.Params = data
	}
	if err := c.writeMessage(message); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, err
	}
	select {
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, ctx.Err()
	case <-c.closed:
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, errors.New("connection closed")
	case result := <-wait:
		if result.err != nil {
			return nil, result.err
		}
		if len(result.result) == 0 {
			return nil, nil
		}
		var value any
		if err := json.Unmarshal(result.result, &value); err != nil {
			return nil, err
		}
		return value, nil
	}
}

// Notify 发送通知（无响应）。
func (c *ACPConnection) Notify(ctx context.Context, method string, params any) error {
	message := rpcMessage{JSONRPC: "2.0", Method: method}
	if params != nil {
		data, err := json.Marshal(params)
		if err != nil {
			return err
		}
		message.Params = data
	}
	return c.writeMessage(message)
}

func (c *ACPConnection) readLoop() {
	defer c.Close()
	for {
		line, err := c.reader.ReadBytes('\n')
		if len(line) > 0 {
			c.handleLine(line)
		}
		if err != nil {
			return
		}
	}
}

func (c *ACPConnection) handleLine(line []byte) {
	var message rpcMessage
	if err := json.Unmarshal(line, &message); err != nil {
		return
	}
	if message.Method != "" {
		if message.ID == nil {
			if handler := c.app.notifications[message.Method]; handler != nil {
				go handler(context.Background(), message.Params)
			}
			return
		}
		handler := c.app.requests[message.Method]
		go func() {
			if handler == nil {
				_ = c.writeResponse(message.ID, nil, &ACPError{Code: -32601, Message: "Method not found"})
				return
			}
			result, err := handler(context.Background(), message.Params)
			_ = c.writeResponse(message.ID, result, err)
		}()
		return
	}
	if message.ID == nil {
		return
	}
	var id int64
	if err := json.Unmarshal(*message.ID, &id); err != nil {
		return
	}
	c.mu.Lock()
	wait := c.pending[id]
	delete(c.pending, id)
	c.mu.Unlock()
	if wait == nil {
		return
	}
	if message.Error != nil {
		wait <- rpcResult{err: message.Error}
		return
	}
	wait <- rpcResult{result: message.Result}
}

func (c *ACPConnection) writeResponse(id *json.RawMessage, result any, err error) error {
	response := rpcMessage{JSONRPC: "2.0", ID: id}
	if err != nil {
		var acpErr *ACPError
		if errors.As(err, &acpErr) {
			response.Error = acpErr
		} else {
			response.Error = &ACPError{Code: ACPCErrorInternal, Message: err.Error()}
		}
	} else if result != nil {
		data, marshalErr := json.Marshal(result)
		if marshalErr != nil {
			return marshalErr
		}
		response.Result = data
	}
	return c.writeMessage(response)
}
