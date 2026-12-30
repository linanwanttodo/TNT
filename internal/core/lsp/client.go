// LSP 客户端：通过 stdio 与语言服务器做 JSON-RPC 通信，管理文档开合与诊断回调。
// 来源：core/lsp/client.ts
package lsp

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
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/startup"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// LspServerConfig 是插件声明的语言服务器启动配置。
type LspServerConfig struct {
	Command               string            `json:"command"`
	Args                  []string          `json:"args,omitempty"`
	Env                   map[string]string `json:"env,omitempty"`
	InitializationOptions any               `json:"initializationOptions,omitempty"`
	Settings              any               `json:"settings,omitempty"`
	ExtensionToLanguage   map[string]string `json:"extensionToLanguage,omitempty"`
}

// LspClientOptions 是客户端选项。
type LspClientOptions struct {
	RootPath      string
	TimeoutMs     int
	OnDiagnostics func(uri string, diagnostics []LspDiagnostic)
	OnServerError func(message string)
}

// DEFAULT_LSP_TIMEOUT_MS 是默认请求超时。
const DEFAULT_LSP_TIMEOUT_MS = 10_000

var languageByExtension = map[string]string{
	".ts":   "typescript",
	".tsx":  "typescriptreact",
	".js":   "javascript",
	".jsx":  "javascriptreact",
	".mjs":  "javascript",
	".cjs":  "javascript",
	".json": "json",
	".md":   "markdown",
	".py":   "python",
	".go":   "go",
	".rs":   "rust",
	".java": "java",
	".yaml": "yaml",
	".yml":  "yaml",
}

// LanguageIdForPath 按扩展名推断 LSP languageId。
func LanguageIdForPath(filePath string) string {
	ext := strings.ToLower(filepath.Ext(filePath))
	if language, ok := languageByExtension[ext]; ok {
		return language
	}
	return "plaintext"
}

// LspProtocolError 是初始化握手返回非法结果时的错误。
type LspProtocolError struct{ Message string }

func (e *LspProtocolError) Error() string { return e.Message }

type pendingEntry struct {
	ch chan rpcResponse
}

type rpcResponse struct {
	result any
	err    error
}

type openDocument struct {
	text       string
	languageID string
	version    int
}

// LspClient 是极简 LSP stdio 客户端。
type LspClient struct {
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	pending  map[int]*pendingEntry
	openDocs map[string]*openDocument
	nextID   int
	disposed bool

	mu                  sync.Mutex
	writeMu             sync.Mutex
	stderrTail          string
	buffer              bytes.Buffer
	bufferMu            sync.Mutex
	timeout             time.Duration
	onDiagnostics       func(uri string, diagnostics []LspDiagnostic)
	onServerError       func(message string)
	extensionToLanguage map[string]string
	exitDone            chan struct{}
}

// Start 启动语言服务器并完成 initialize 握手。
func Start(ctx context.Context, config LspServerConfig, options LspClientOptions) (*LspClient, error) {
	command := config.Command
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" && (strings.HasSuffix(strings.ToLower(command), ".cmd") || strings.HasSuffix(strings.ToLower(command), ".bat")) {
		args := append([]string{"/c", command}, config.Args...)
		cmd = exec.Command("cmd", args...)
	} else {
		cmd = exec.Command(command, config.Args...)
	}
	cmd.Dir = options.RootPath
	env := append([]string{}, os.Environ()...)
	for key, value := range config.Env {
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
		// 对齐 TS：spawn 失败会经 fail() 触发 onServerError 再抛错。
		if options.OnServerError != nil {
			options.OnServerError(err.Error())
		}
		return nil, err
	}

	timeout := time.Duration(options.TimeoutMs) * time.Millisecond
	if options.TimeoutMs <= 0 {
		timeout = time.Duration(DEFAULT_LSP_TIMEOUT_MS) * time.Millisecond
	}
	client := &LspClient{
		cmd:                 cmd,
		stdin:               stdin,
		pending:             map[int]*pendingEntry{},
		openDocs:            map[string]*openDocument{},
		nextID:              1,
		timeout:             timeout,
		onDiagnostics:       options.OnDiagnostics,
		onServerError:       options.OnServerError,
		extensionToLanguage: config.ExtensionToLanguage,
		exitDone:            make(chan struct{}),
	}
	if client.extensionToLanguage == nil {
		client.extensionToLanguage = map[string]string{}
	}
	client.wire(stdout, stderr)
	if _, err := client.handshake(ctx, config, options); err != nil {
		_ = client.dispose(context.Background())
		return nil, err
	}
	return client, nil
}

func (c *LspClient) wire(stdout, stderr io.Reader) {
	go func() {
		reader := bufio.NewReaderSize(stdout, 64*1024)
		buf := make([]byte, 32*1024)
		for {
			n, err := reader.Read(buf)
			if n > 0 {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				c.ingest(chunk)
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		reader := bufio.NewReader(stderr)
		buf := make([]byte, 4096)
		for {
			n, err := reader.Read(buf)
			if n > 0 {
				c.mu.Lock()
				c.stderrTail += string(buf[:n])
				if len(c.stderrTail) > 2000 {
					c.stderrTail = c.stderrTail[len(c.stderrTail)-2000:]
				}
				c.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		waitErr := c.cmd.Wait()
		close(c.exitDone)
		c.mu.Lock()
		disposed := c.disposed
		c.mu.Unlock()
		if disposed {
			return
		}
		detail := "code 0"
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			if status, ok := exitErr.Sys().(interface{ Signaled() bool }); ok && status.Signaled() {
				detail = "signal " + exitErr.Error()
			} else {
				detail = fmt.Sprintf("code %d", exitErr.ExitCode())
			}
		}
		c.mu.Lock()
		tail := c.stderrTail
		c.mu.Unlock()
		message := fmt.Sprintf("language server exited (%s)", detail)
		if strings.TrimSpace(tail) != "" {
			message += ": " + strings.TrimSpace(tail)
		}
		c.fail(message)
	}()
}

func (c *LspClient) handshake(ctx context.Context, config LspServerConfig, options LspClientOptions) (*LspClient, error) {
	params := map[string]any{
		"processId": os.Getpid(),
		"rootUri":   util.LocalPathToUri(options.RootPath),
		"capabilities": map[string]any{
			"textDocument": map[string]any{"publishDiagnostics": map[string]any{}},
		},
		"clientInfo": map[string]any{"name": "tnt", "version": startup.GetVersion("")},
	}
	if config.InitializationOptions != nil {
		params["initializationOptions"] = config.InitializationOptions
	}
	result, err := c.request(ctx, "initialize", params)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, &LspProtocolError{Message: i18n.T("lsp.noInitializeResponse", nil)}
	}
	if _, ok := result.(map[string]any); !ok {
		return nil, &LspProtocolError{Message: i18n.T("lsp.noInitializeResponse", nil)}
	}
	c.notify("initialized", map[string]any{})
	if config.Settings != nil {
		c.notify("workspace/didChangeConfiguration", map[string]any{"settings": config.Settings})
	}
	return c, nil
}

// Request 发送带 id 的请求并等待响应或超时（LspClientHandle 接口）。
func (c *LspClient) Request(method string, params any) (any, error) {
	return c.request(context.Background(), method, params)
}

// RequestWithContext 是带取消上下文的请求版本。
func (c *LspClient) RequestWithContext(ctx context.Context, method string, params any) (any, error) {
	return c.request(ctx, method, params)
}

func (c *LspClient) request(ctx context.Context, method string, params any) (any, error) {
	c.mu.Lock()
	if c.disposed {
		c.mu.Unlock()
		return nil, errors.New("language server client is closed")
	}
	id := c.nextID
	c.nextID++
	entry := &pendingEntry{ch: make(chan rpcResponse, 1)}
	c.pending[id] = entry
	c.mu.Unlock()

	c.send(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})

	timer := time.NewTimer(c.timeout)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		c.removePending(id)
		return nil, ctx.Err()
	case <-timer.C:
		c.removePending(id)
		return nil, fmt.Errorf("language server did not answer %s within %dms", method, c.timeout.Milliseconds())
	case response := <-entry.ch:
		return response.result, response.err
	}
}

func (c *LspClient) removePending(id int) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

// Notify 发送无 id 的通知。
func (c *LspClient) Notify(method string, params any) {
	c.notify(method, params)
}

func (c *LspClient) notify(method string, params any) {
	c.mu.Lock()
	disposed := c.disposed
	c.mu.Unlock()
	if disposed {
		return
	}
	c.send(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func (c *LspClient) send(payload any) {
	c.mu.Lock()
	disposed := c.disposed
	c.mu.Unlock()
	if disposed {
		return
	}
	c.sendFrame(payload)
}

func (c *LspClient) sendFrame(payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.stdin == nil {
		return
	}
	_, _ = io.WriteString(c.stdin, fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body)))
	_, _ = c.stdin.Write(body)
}

// OpenDocument 向服务端打开一个文档。
func (c *LspClient) OpenDocument(filePath, text string) {
	uri := documentURI(filePath)
	ext := strings.ToLower(filepath.Ext(filePath))
	languageID, ok := c.extensionToLanguage[ext]
	if !ok {
		languageID = LanguageIdForPath(filePath)
	}
	c.openDocs[uri] = &openDocument{text: text, languageID: languageID, version: 1}
	c.notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{
			"uri":        uri,
			"languageId": languageID,
			"version":    1,
			"text":       text,
		},
	})
}

// OpenOrUpdate 打开文档或推送新文本。
func (c *LspClient) OpenOrUpdate(filePath, text string) {
	uri := documentURI(filePath)
	if _, ok := c.openDocs[uri]; ok {
		c.UpdateDocument(filePath, text)
		return
	}
	c.OpenDocument(filePath, text)
}

// UpdateDocument 为已打开文档推送全文变更。
func (c *LspClient) UpdateDocument(filePath, text string) {
	uri := documentURI(filePath)
	open, ok := c.openDocs[uri]
	if !ok {
		return
	}
	open.text = text
	open.version += 1
	c.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": uri, "version": open.version},
		"contentChanges": []map[string]any{{"text": text}},
	})
}

// KillNow 立即杀死服务器（仅同步操作，用于进程退出）。
func (c *LspClient) KillNow() {
	c.mu.Lock()
	if c.disposed {
		c.mu.Unlock()
		return
	}
	c.disposed = true
	pending := c.pending
	c.pending = map[int]*pendingEntry{}
	c.mu.Unlock()
	for _, entry := range pending {
		select {
		case entry.ch <- rpcResponse{err: errors.New("language server client is closed")}:
		default:
		}
	}
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	if c.stdin != nil {
		_ = c.stdin.Close()
	}
}

// Dispose 发送 didClose/shutdown/exit，关闭进程并等待回收。
func (c *LspClient) Dispose() error {
	return c.dispose(context.Background())
}

func (c *LspClient) dispose(ctx context.Context) error {
	c.mu.Lock()
	disposed := c.disposed
	c.mu.Unlock()
	if disposed {
		c.waitForExit()
		return nil
	}
	for uri := range c.openDocs {
		c.sendFrame(map[string]any{
			"jsonrpc": "2.0",
			"method":  "textDocument/didClose",
			"params":  map[string]any{"textDocument": map[string]any{"uri": uri}},
		})
	}
	c.openDocs = map[string]*openDocument{}
	_, _ = c.request(ctx, "shutdown", nil)

	c.mu.Lock()
	c.disposed = true
	c.mu.Unlock()
	c.sendFrame(map[string]any{"jsonrpc": "2.0", "method": "exit"})
	c.KillNow()
	c.waitForExit()
	return nil
}

func (c *LspClient) waitForExit() {
	select {
	case <-c.exitDone:
	case <-time.After(2 * time.Second):
	}
}

func (c *LspClient) fail(message string) {
	c.mu.Lock()
	pending := c.pending
	c.pending = map[int]*pendingEntry{}
	c.disposed = true
	c.mu.Unlock()
	for _, entry := range pending {
		select {
		case entry.ch <- rpcResponse{err: errors.New(message)}:
		default:
		}
	}
	if c.onServerError != nil {
		c.onServerError(message)
	}
}

func (c *LspClient) ingest(chunk []byte) {
	c.bufferMu.Lock()
	c.buffer.Write(chunk)
	for {
		data := c.buffer.Bytes()
		headerEnd := bytes.Index(data, []byte("\r\n\r\n"))
		if headerEnd == -1 {
			c.bufferMu.Unlock()
			return
		}
		header := string(data[:headerEnd])
		length := -1
		for _, line := range strings.Split(header, "\r\n") {
			if strings.HasPrefix(strings.ToLower(line), "content-length:") {
				value := strings.TrimSpace(line[len("content-length:"):])
				if parsed, err := strconv.Atoi(value); err == nil {
					length = parsed
				}
			}
		}
		start := headerEnd + 4
		if length < 0 {
			remaining := append([]byte{}, data[start:]...)
			c.buffer.Reset()
			c.buffer.Write(remaining)
			continue
		}
		if len(data) < start+length {
			c.bufferMu.Unlock()
			return
		}
		body := string(data[start : start+length])
		remaining := append([]byte{}, data[start+length:]...)
		c.buffer.Reset()
		c.buffer.Write(remaining)
		c.bufferMu.Unlock()
		c.dispatch(body)
		c.bufferMu.Lock()
	}
}

func (c *LspClient) dispatch(body string) {
	var message struct {
		ID     *float64        `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
		Result any             `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &message); err != nil {
		return
	}
	if message.Method == "textDocument/publishDiagnostics" {
		var params struct {
			URI         string          `json:"uri"`
			Diagnostics []LspDiagnostic `json:"diagnostics"`
		}
		if err := json.Unmarshal(message.Params, &params); err == nil && params.URI != "" && c.onDiagnostics != nil {
			c.onDiagnostics(params.URI, params.Diagnostics)
		}
		return
	}
	if message.ID == nil {
		return
	}
	id := int(*message.ID)
	c.mu.Lock()
	entry, ok := c.pending[id]
	if ok {
		delete(c.pending, id)
	}
	c.mu.Unlock()
	if !ok {
		return
	}
	if message.Error != nil {
		text := message.Error.Message
		if text == "" {
			text = "language server returned an error"
		}
		entry.ch <- rpcResponse{err: errors.New(text)}
		return
	}
	entry.ch <- rpcResponse{result: message.Result}
}

func documentURI(filePath string) string {
	absolute, err := filepath.Abs(filePath)
	if err != nil {
		absolute = filePath
	}
	return util.LocalPathToUri(absolute)
}

func init() {
	// 把 LspManager 的启动钩子接到真实客户端上。
	LspClientStarter = func(declaration LspServerDeclaration, command, rootPath string, onDiagnostics func(uri string, diagnostics []any), onServerError func(message string)) (LspClientHandle, error) {
		config := LspServerConfig{
			Command:               command,
			Args:                  declaration.Args,
			Env:                   declaration.Env,
			InitializationOptions: declaration.InitializationOptions,
			Settings:              declaration.Settings,
			ExtensionToLanguage:   declaration.ExtensionToLanguage,
		}
		options := LspClientOptions{
			RootPath:      rootPath,
			OnServerError: onServerError,
		}
		if onDiagnostics != nil {
			options.OnDiagnostics = func(uri string, diagnostics []LspDiagnostic) {
				raw := make([]any, 0, len(diagnostics))
				for _, diagnostic := range diagnostics {
					raw = append(raw, map[string]any{
						"message":  diagnostic.Message,
						"severity": diagnostic.Severity,
						"source":   diagnostic.Source,
						"range":    diagnostic.Range,
					})
				}
				onDiagnostics(uri, raw)
			}
		}
		client, err := Start(context.Background(), config, options)
		if err != nil {
			return nil, err
		}
		return client, nil
	}
}
