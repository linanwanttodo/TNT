// MCP 连接：管理一个 MCP server 的传输（stdio / SSE / streamable HTTP / websocket）、
// 初始化握手、能力发现（resources / tools / prompts）与错误收集。
//
// 本文件内含一个最小 MCP JSON-RPC 2.0 客户端（替代 @modelcontextprotocol/sdk 的 Client 与传输）。
//
// 来源：core/context/mcp/MCPConnection.ts
package mcp

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/linanwanttodo/TNT/internal/core"
	yaml "github.com/linanwanttodo/TNT/internal/core/config/yaml"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/interfaces"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/load"
)

// DefaultMCPTimeout 是 MCP 连接的默认超时（20 秒，毫秒）。
const DefaultMCPTimeout = 20_000

// Windows 上是批处理脚本、需要 cmd.exe 执行的命令。
var windowsBatchCommands = []string{"npx", "uv", "uvx", "pnpx", "dlx", "nx", "bunx"}

var commonsEnvVars = []string{"HOME", "USER", "USERPROFILE", "LOGNAME", "USERNAME"}

func is401Error(err error) bool {
	if err == nil {
		return false
	}
	message := err.Error()
	return strings.Contains(message, "401") || strings.Contains(message, "Unauthorized")
}

// MCPExtras 是连接所需的外部依赖。
type MCPExtras struct {
	IDE core.IDE
}

// ---------------------------------------------------------------
// 最小 MCP 客户端与传输
// ---------------------------------------------------------------

// MCPServerCapabilities 是服务端在 initialize 中声明的能力。
type MCPServerCapabilities struct {
	Raw map[string]any
}

// Has 判断服务端是否声明了某项能力（键存在且非 null）。
func (c *MCPServerCapabilities) Has(name string) bool {
	if c == nil || c.Raw == nil {
		return false
	}
	value, ok := c.Raw[name]
	return ok && value != nil
}

// MCPTransport 是 JSON-RPC 消息的底层传输。
type MCPTransport interface {
	Start(ctx context.Context, onMessage func(raw []byte), onClose func(err error)) error
	Send(ctx context.Context, raw []byte) error
	Close() error
}

// MCPClientAPI 是 MCP 客户端接口，测试可替换为假实现。
type MCPClientAPI interface {
	Close() error
	Connect(ctx context.Context, transport MCPTransport) error
	GetServerCapabilities() *MCPServerCapabilities
	ListResources(ctx context.Context) ([]core.MCPResource, error)
	ListResourceTemplates(ctx context.Context) ([]core.MCPResourceTemplate, error)
	ListTools(ctx context.Context) ([]core.MCPTool, error)
	ListPrompts(ctx context.Context) ([]core.MCPPrompt, error)
	ReadResource(ctx context.Context, uri string) (any, error)
	GetPrompt(ctx context.Context, name string, args map[string]string) (any, error)
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  any             `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type mcpClient struct {
	mu           sync.Mutex
	nextID       int
	pending      map[int]chan rpcEnvelope
	transport    MCPTransport
	capabilities *MCPServerCapabilities
	closed       bool
}

func newMCPClient() *mcpClient {
	return &mcpClient{pending: map[int]chan rpcEnvelope{}}
}

func (c *mcpClient) handleMessage(raw []byte) {
	var envelope rpcEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return
	}
	if len(envelope.ID) == 0 {
		return
	}
	var id int
	if err := json.Unmarshal(envelope.ID, &id); err != nil {
		return
	}
	c.mu.Lock()
	ch := c.pending[id]
	delete(c.pending, id)
	c.mu.Unlock()
	if ch != nil {
		ch <- envelope
	}
}

func (c *mcpClient) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, errors.New("client closed")
	}
	c.nextID++
	id := c.nextID
	ch := make(chan rpcEnvelope, 1)
	c.pending[id] = ch
	transport := c.transport
	c.mu.Unlock()

	raw, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	})
	if err != nil {
		return nil, err
	}
	if err := transport.Send(ctx, raw); err != nil {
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
	case envelope := <-ch:
		if envelope.Error != nil {
			return nil, fmt.Errorf("%s: %s", method, envelope.Error.Message)
		}
		return envelope.Result, nil
	}
}

func (c *mcpClient) notify(ctx context.Context, method string, params any) error {
	raw, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
	if err != nil {
		return err
	}
	return c.transport.Send(ctx, raw)
}

func (c *mcpClient) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	transport := c.transport
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	c.mu.Unlock()
	if transport != nil {
		return transport.Close()
	}
	return nil
}

func (c *mcpClient) Connect(ctx context.Context, transport MCPTransport) error {
	c.mu.Lock()
	c.transport = transport
	c.closed = false
	c.mu.Unlock()
	if err := transport.Start(ctx, c.handleMessage, func(error) {}); err != nil {
		return err
	}
	result, err := c.request(ctx, "initialize", map[string]any{
		"protocolVersion": "2025-03-26",
		"capabilities":    map[string]any{},
		"clientInfo": map[string]any{
			"name":    "continue-client",
			"version": "1.0.0",
		},
	})
	if err != nil {
		return err
	}
	var initResult struct {
		Capabilities map[string]any `json:"capabilities"`
	}
	if err := json.Unmarshal(result, &initResult); err != nil {
		return err
	}
	c.capabilities = &MCPServerCapabilities{Raw: initResult.Capabilities}
	_ = c.notify(ctx, "notifications/initialized", map[string]any{})
	return nil
}

func (c *mcpClient) GetServerCapabilities() *MCPServerCapabilities {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.capabilities
}

func (c *mcpClient) listAll(ctx context.Context, method, field string) ([]json.RawMessage, error) {
	var items []json.RawMessage
	cursor := ""
	for {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		result, err := c.request(ctx, method, params)
		if err != nil {
			return nil, err
		}
		var page struct {
			NextCursor string         `json:"nextCursor"`
			Items      map[string]any `json:"-"`
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(result, &raw); err != nil {
			return nil, err
		}
		_ = page
		var list []json.RawMessage
		if encoded, ok := raw[field]; ok {
			if err := json.Unmarshal(encoded, &list); err != nil {
				return nil, err
			}
		}
		items = append(items, list...)
		if encoded, ok := raw["nextCursor"]; ok {
			var next string
			if json.Unmarshal(encoded, &next) == nil && next != "" {
				cursor = next
				continue
			}
		}
		break
	}
	return items, nil
}

func (c *mcpClient) ListResources(ctx context.Context) ([]core.MCPResource, error) {
	raw, err := c.listAll(ctx, "resources/list", "resources")
	if err != nil {
		return nil, err
	}
	out := make([]core.MCPResource, 0, len(raw))
	for _, item := range raw {
		var resource core.MCPResource
		if json.Unmarshal(item, &resource) == nil {
			out = append(out, resource)
		}
	}
	return out, nil
}

func (c *mcpClient) ListResourceTemplates(ctx context.Context) ([]core.MCPResourceTemplate, error) {
	raw, err := c.listAll(ctx, "resources/templates/list", "resourceTemplates")
	if err != nil {
		return nil, err
	}
	out := make([]core.MCPResourceTemplate, 0, len(raw))
	for _, item := range raw {
		var template core.MCPResourceTemplate
		if json.Unmarshal(item, &template) == nil {
			out = append(out, template)
		}
	}
	return out, nil
}

func (c *mcpClient) ListTools(ctx context.Context) ([]core.MCPTool, error) {
	raw, err := c.listAll(ctx, "tools/list", "tools")
	if err != nil {
		return nil, err
	}
	out := make([]core.MCPTool, 0, len(raw))
	for _, item := range raw {
		var tool core.MCPTool
		if json.Unmarshal(item, &tool) == nil {
			out = append(out, tool)
		}
	}
	return out, nil
}

func (c *mcpClient) ListPrompts(ctx context.Context) ([]core.MCPPrompt, error) {
	raw, err := c.listAll(ctx, "prompts/list", "prompts")
	if err != nil {
		return nil, err
	}
	out := make([]core.MCPPrompt, 0, len(raw))
	for _, item := range raw {
		var prompt core.MCPPrompt
		if json.Unmarshal(item, &prompt) == nil {
			out = append(out, prompt)
		}
	}
	return out, nil
}

func (c *mcpClient) ReadResource(ctx context.Context, uri string) (any, error) {
	result, err := c.request(ctx, "resources/read", map[string]any{"uri": uri})
	if err != nil {
		return nil, err
	}
	var decoded any
	_ = json.Unmarshal(result, &decoded)
	return decoded, nil
}

func (c *mcpClient) GetPrompt(ctx context.Context, name string, args map[string]string) (any, error) {
	if args == nil {
		args = map[string]string{}
	}
	result, err := c.request(ctx, "prompts/get", map[string]any{
		"name":      name,
		"arguments": args,
	})
	if err != nil {
		return nil, err
	}
	var decoded any
	_ = json.Unmarshal(result, &decoded)
	return decoded, nil
}

// ---------------------------------------------------------------
// 传输实现
// ---------------------------------------------------------------

type stdioTransport struct {
	command   string
	args      []string
	env       map[string]string
	cwd       string
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	writeMu   sync.Mutex
	onStderr  func(string)
	closeOnce sync.Once
}

func (t *stdioTransport) Start(ctx context.Context, onMessage func([]byte), onClose func(error)) error {
	cmd := exec.Command(t.command, t.args...)
	if t.cwd != "" {
		cmd.Dir = t.cwd
	}
	cmd.Env = make([]string, 0, len(t.env))
	for key, value := range t.env {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		// 保持与 Node child_process 一致的 "spawn <cmd> ENOENT" 文案，上层据此给出安装提示。
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("spawn %s enoent", t.command)
		}
		return err
	}
	t.cmd = cmd
	t.stdin = stdin
	go func() {
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line != "" {
				onMessage([]byte(line))
			}
		}
		onClose(scanner.Err())
	}()
	go func() {
		reader := bufio.NewReader(stderr)
		for {
			line, err := reader.ReadString('\n')
			if line != "" && t.onStderr != nil {
				t.onStderr(line)
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}

func (t *stdioTransport) Send(ctx context.Context, raw []byte) error {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	if t.stdin == nil {
		return errors.New("stdio transport not started")
	}
	_, err := t.stdin.Write(append(raw, '\n'))
	return err
}

func (t *stdioTransport) Close() error {
	var err error
	t.closeOnce.Do(func() {
		if t.stdin != nil {
			_ = t.stdin.Close()
		}
		if t.cmd != nil && t.cmd.Process != nil {
			err = t.cmd.Process.Kill()
		}
	})
	return err
}

func newHTTPClientFor(options *core.RequestOptions) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if options != nil && options.VerifySSL != nil && !*options.VerifySSL {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	return &http.Client{Transport: transport}
}

func headersFor(options *core.RequestOptions, apiKey string) map[string]string {
	headers := map[string]string{}
	if options != nil {
		for key, value := range options.Headers {
			headers[key] = value
		}
	}
	if apiKey != "" {
		headers["Authorization"] = "Bearer " + apiKey
	}
	return headers
}

type httpTransport struct {
	endpoint string
	headers  map[string]string
	client   *http.Client
	onMsg    func([]byte)
	onErr    func(error)
}

func (t *httpTransport) Start(ctx context.Context, onMessage func([]byte), onClose func(error)) error {
	t.onMsg = onMessage
	t.onErr = onClose
	return nil
}

func (t *httpTransport) Send(ctx context.Context, raw []byte) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, strings.NewReader(string(raw)))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	for key, value := range t.headers {
		request.Header.Set(key, value)
	}
	var httpClient = t.client
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	response, err := httpClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d %s", response.StatusCode, response.Status)
	}
	contentType := response.Header.Get("Content-Type")
	if strings.Contains(contentType, "text/event-stream") {
		scanner := bufio.NewScanner(response.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "data:") {
				payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				if payload != "" && t.onMsg != nil {
					t.onMsg([]byte(payload))
				}
			}
		}
		return scanner.Err()
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return err
	}
	if len(body) > 0 && t.onMsg != nil {
		t.onMsg(body)
	}
	return nil
}

func (t *httpTransport) Close() error { return nil }

type sseTransport struct {
	endpoint string
	headers  map[string]string
	client   *http.Client
	postURL  string
	mu       sync.Mutex
	onMsg    func([]byte)
	cancel   context.CancelFunc
}

func (t *sseTransport) Start(ctx context.Context, onMessage func([]byte), onClose func(error)) error {
	t.onMsg = onMessage
	streamCtx, cancel := context.WithCancel(ctx)
	t.cancel = cancel
	request, err := http.NewRequestWithContext(streamCtx, http.MethodGet, t.endpoint, nil)
	if err != nil {
		return err
	}
	for key, value := range t.headers {
		request.Header.Set(key, value)
	}
	response, err := t.client.Do(request)
	if err != nil {
		return err
	}
	if response.StatusCode >= 400 {
		response.Body.Close()
		return fmt.Errorf("HTTP %d %s", response.StatusCode, response.Status)
	}
	go func() {
		defer response.Body.Close()
		scanner := bufio.NewScanner(response.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "event:") {
				event := strings.TrimSpace(strings.TrimPrefix(line, "event:"))
				if event == "endpoint" && scanner.Scan() {
					data := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "data:"))
					t.mu.Lock()
					if parsed, err := url.Parse(t.endpoint); err == nil {
						if resolved, err := parsed.Parse(data); err == nil {
							t.postURL = resolved.String()
						}
					}
					t.mu.Unlock()
				}
				continue
			}
			if strings.HasPrefix(line, "data:") {
				payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				if payload != "" {
					t.onMsg([]byte(payload))
				}
			}
		}
		if err := scanner.Err(); err != nil {
			onClose(err)
		}
	}()
	return nil
}

func (t *sseTransport) Send(ctx context.Context, raw []byte) error {
	t.mu.Lock()
	postURL := t.postURL
	t.mu.Unlock()
	if postURL == "" {
		postURL = t.endpoint
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, postURL, strings.NewReader(string(raw)))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	for key, value := range t.headers {
		request.Header.Set(key, value)
	}
	response, err := t.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d %s", response.StatusCode, response.Status)
	}
	// SSE 传输的响应通过事件流返回，POST 可能只返回 202。
	return nil
}

func (t *sseTransport) Close() error {
	if t.cancel != nil {
		t.cancel()
	}
	return nil
}

type websocketTransport struct {
	endpoint string
	headers  map[string]string
	conn     *websocket.Conn
	writeMu  sync.Mutex
}

func (t *websocketTransport) Start(ctx context.Context, onMessage func([]byte), onClose func(error)) error {
	dialer := websocket.Dialer{}
	headers := http.Header{}
	for key, value := range t.headers {
		headers.Set(key, value)
	}
	conn, _, err := dialer.DialContext(ctx, t.endpoint, headers)
	if err != nil {
		return err
	}
	t.conn = conn
	go func() {
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				onClose(err)
				return
			}
			onMessage(data)
		}
	}()
	return nil
}

func (t *websocketTransport) Send(ctx context.Context, raw []byte) error {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	if t.conn == nil {
		return errors.New("websocket transport not started")
	}
	return t.conn.WriteMessage(websocket.TextMessage, raw)
}

func (t *websocketTransport) Close() error {
	if t.conn != nil {
		return t.conn.Close()
	}
	return nil
}

// ---------------------------------------------------------------
// MCPConnection
// ---------------------------------------------------------------

// MCPConnection 是一个 MCP server 的连接句柄。
type MCPConnection struct {
	Options yaml.InternalMcpOptions
	Extras  *MCPExtras

	Client              MCPClientAPI
	Status              core.MCPConnectionStatus
	IsProtectedResource bool
	Errors              []string
	Infos               []string
	Prompts             []core.MCPPrompt
	Tools               []core.MCPTool
	Resources           []core.MCPResource
	ResourceTemplates   []core.MCPResourceTemplate

	transport   MCPTransport
	stdioOutput struct {
		stdout string
		stderr string
	}
	stdioMu        sync.Mutex
	mu             sync.Mutex
	connectionBusy bool
	connectionDone chan struct{}
	abortContext   context.Context
	abortCancel    context.CancelFunc
}

// NewMCPConnection 创建连接；传输在 ConnectClient 时才构建，避免构造函数阻塞。
func NewMCPConnection(options yaml.InternalMcpOptions, extras *MCPExtras) *MCPConnection {
	ctx, cancel := context.WithCancel(context.Background())
	return &MCPConnection{
		Options:           options,
		Extras:            extras,
		Status:            "not-connected",
		Errors:            []string{},
		Infos:             []string{},
		Prompts:           []core.MCPPrompt{},
		Tools:             []core.MCPTool{},
		Resources:         []core.MCPResource{},
		ResourceTemplates: []core.MCPResourceTemplate{},
		abortContext:      ctx,
		abortCancel:       cancel,
	}
}

// Abort 取消进行中的连接与请求（对应 TS 的 abortController.abort()）。
func (c *MCPConnection) Abort() {
	c.mu.Lock()
	cancel := c.abortCancel
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Disconnect 关闭连接；disable 为 true 时状态置为 disabled。
func (c *MCPConnection) Disconnect(disable bool) error {
	c.Abort()
	if c.Client != nil {
		_ = c.Client.Close()
	}
	if c.transport != nil {
		_ = c.transport.Close()
	}
	if disable {
		c.Status = "disabled"
	} else {
		c.Status = "not-connected"
	}
	return nil
}

// GetStatus 返回当前状态快照。
func (c *MCPConnection) GetStatus() core.MCPServerStatus {
	options := c.Options
	transportOptions := core.TransportOptions{
		Type:           options.Type,
		Command:        options.Command,
		Args:           options.Args,
		Env:            options.Env,
		Cwd:            options.Cwd,
		URL:            options.URL,
		RequestOptions: options.RequestOptions,
		APIKey:         options.APIKey,
		ID:             options.ID,
		Name:           options.Name,
		FaviconURL:     options.FaviconURL,
		Timeout:        options.Timeout,
		SourceFile:     options.SourceFile,
	}
	return core.MCPServerStatus{
		TransportOptions:    transportOptions,
		Status:              c.Status,
		Errors:              append([]string{}, c.Errors...),
		Infos:               append([]string{}, c.Infos...),
		IsProtectedResource: c.IsProtectedResource,
		Prompts:             append([]core.MCPPrompt{}, c.Prompts...),
		Tools:               append([]core.MCPTool{}, c.Tools...),
		Resources:           append([]core.MCPResource{}, c.Resources...),
		ResourceTemplates:   append([]core.MCPResourceTemplate{}, c.ResourceTemplates...),
	}
}

// ConnectClient 建立连接（forceRefresh 为 false 时复用已连接/在途连接）。
func (c *MCPConnection) ConnectClient(ctx context.Context, forceRefresh bool, external context.Context) error {
	if c.Status == "disabled" {
		return nil
	}
	if !forceRefresh {
		c.mu.Lock()
		if c.Status == "connected" {
			c.mu.Unlock()
			return nil
		}
		if c.connectionBusy && c.connectionDone != nil {
			done := c.connectionDone
			c.mu.Unlock()
			select {
			case <-done:
			case <-ctx.Done():
				return ctx.Err()
			case <-external.Done():
				return external.Err()
			}
			return nil
		}
		c.mu.Unlock()
	}

	c.mu.Lock()
	if c.Client == nil {
		c.Client = newMCPClient()
	}
	if c.abortCancel != nil {
		c.abortCancel()
	}
	abortCtx, abortCancel := context.WithCancel(external)
	c.abortContext = abortCtx
	c.abortCancel = abortCancel
	done := make(chan struct{})
	c.connectionDone = done
	c.connectionBusy = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.connectionBusy = false
		if c.connectionDone == done {
			c.connectionDone = nil
		}
		c.mu.Unlock()
		close(done)
	}()

	c.Status = "connecting"
	c.Tools = []core.MCPTool{}
	c.Prompts = []core.MCPPrompt{}
	c.Resources = []core.MCPResource{}
	c.ResourceTemplates = []core.MCPResourceTemplate{}
	c.Errors = []string{}
	c.Infos = []string{}
	c.stdioMu.Lock()
	c.stdioOutput.stdout = ""
	c.stdioOutput.stderr = ""
	c.stdioMu.Unlock()

	// 当前只为 sse 传输做 OAuth。
	if c.Options.Type == "sse" {
		if c.Options.RequestOptions == nil {
			c.Options.RequestOptions = &core.RequestOptions{Headers: map[string]string{}}
		} else if c.Options.RequestOptions.Headers == nil {
			c.Options.RequestOptions.Headers = map[string]string{}
		}
		accessToken := GetOauthToken(c.Options.URL, c.ideFromExtras())
		if accessToken != "" {
			c.IsProtectedResource = true
			headers := map[string]string{}
			for key, value := range c.Options.RequestOptions.Headers {
				headers[key] = value
			}
			headers["Authorization"] = "Bearer " + accessToken
			c.Options.RequestOptions.Headers = headers
		}
	}

	encodedOptions, _ := json.Marshal(c.Options)
	vars := load.GetTemplateVariables(string(encodedOptions))
	unrendered := make([]string, 0, len(vars))
	for _, v := range vars {
		stripped := strings.Replace(v, "secrets.", "", 1)
		if decoded, err := interfaces.DecodeSecretLocation(stripped); err == nil {
			unrendered = append(unrendered, decoded.SecretName)
		} else {
			unrendered = append(unrendered, stripped)
		}
	}
	if len(unrendered) > 0 {
		c.Errors = append(c.Errors, "\nFor personal use you can set the secret as an environment variable (e.g. in your shell profile or .tnt config) or pass it directly to the CLI environment.\nTNT stores secrets locally and does not use an external hub.")
	}

	timeoutMs := c.Options.Timeout
	if timeoutMs <= 0 {
		timeoutMs = DefaultMCPTimeout
	}
	connectCtx, cancel := context.WithTimeout(abortCtx, time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	err := c.connectAndLoad(connectCtx)
	if err != nil {
		if abortCtx.Err() != nil {
			// 被刷新或取消：静默结束。
			return nil
		}
		c.handleConnectError(err)
		return nil
	}
	c.Status = "connected"
	return nil
}

func (c *MCPConnection) ideFromExtras() core.IDE {
	if c.Extras == nil {
		return nil
	}
	return c.Extras.IDE
}

func (c *MCPConnection) connectAndLoad(ctx context.Context) error {
	// 配置只有 URL 没写 type 时先试 streamable-http，失败再回退 sse。
	if c.Options.Command == "" && c.Options.Type == "" {
		httpT, httpErr := c.constructHTTPTransport()
		if httpErr != nil {
			return httpErr
		}
		connectErr := c.Client.Connect(ctx, httpT)
		if connectErr != nil {
			if sseT, sseErr := c.constructSSETransport(); sseErr == nil {
				if c.Client = newMCPClient(); true {
					if err := c.Client.Connect(ctx, sseT); err == nil {
						c.transport = sseT
						connectErr = nil
					} else {
						connectErr = fmt.Errorf(
							"MCP config with URL and no type specified failed both SSE and HTTP connection: %s",
							err.Error(),
						)
					}
				}
			}
		} else {
			c.transport = httpT
		}
		if connectErr != nil {
			return connectErr
		}
	} else {
		transport, err := c.buildTransport(ctx)
		if err != nil {
			return err
		}
		if err := c.Client.Connect(ctx, transport); err != nil {
			return err
		}
		c.transport = transport
	}

	capabilities := c.Client.GetServerCapabilities()
	if capabilities.Has("resources") {
		if resources, err := c.Client.ListResources(ctx); err != nil {
			message := "Error loading resources for MCP Server " + c.Options.Name
			message += ": " + err.Error()
			c.Errors = append(c.Errors, message)
		} else {
			c.Resources = resources
		}
		if templates, err := c.Client.ListResourceTemplates(ctx); err != nil {
			message := "Error loading resource templates for MCP Server " + c.Options.Name
			message += ": " + err.Error()
			c.Errors = append(c.Errors, message)
		} else {
			c.ResourceTemplates = templates
		}
	}
	if capabilities.Has("tools") {
		if tools, err := c.Client.ListTools(ctx); err != nil {
			message := "Error loading tools for MCP Server " + c.Options.Name
			message += ": " + err.Error()
			c.Errors = append(c.Errors, message)
		} else {
			c.Tools = tools
		}
	}
	if capabilities.Has("prompts") {
		if prompts, err := c.Client.ListPrompts(ctx); err != nil {
			message := "Error loading prompts for MCP Server " + c.Options.Name
			message += ": " + err.Error()
			c.Errors = append(c.Errors, message)
		} else {
			c.Prompts = prompts
		}
	}
	return nil
}

func (c *MCPConnection) buildTransport(ctx context.Context) (MCPTransport, error) {
	if c.Options.Command != "" {
		return c.constructStdioTransport(ctx)
	}
	switch c.Options.Type {
	case "sse":
		return c.constructSSETransport()
	case "streamable-http":
		return c.constructHTTPTransport()
	case "websocket":
		return c.constructWebsocketTransport()
	default:
		return nil, fmt.Errorf("Unsupported transport type: %s", c.Options.Type)
	}
}

func (c *MCPConnection) handleConnectError(err error) {
	message := fmt.Sprintf("Failed to connect to %q\n", c.Options.Name)
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "spawn") && strings.Contains(lower, "enoent") {
		parts := strings.Split(lower, " ")
		command := ""
		if len(parts) > 1 {
			command = parts[1]
		}
		message += fmt.Sprintf("Error: command %q not found. To use this MCP server, install the %s CLI.", command, command)
		if command == "uv" || command == "uvx" {
			c.Infos = append(c.Infos, `Please install uv by following the installation guide: <a href="https://docs.astral.sh/uv/getting-started/installation/">https://docs.astral.sh/uv/getting-started/installation/</a>`)
		}
		if command == "node" || command == "npx" {
			c.Infos = append(c.Infos, `Please install npx by following the installation guide: <a href="https://docs.npmjs.com/downloading-and-installing-node-js-and-npm">https://docs.npmjs.com/downloading-and-installing-node-js-and-npm</a>`)
		}
	} else {
		message += "Error: " + err.Error()
	}
	if is401Error(err) {
		c.IsProtectedResource = true
	}
	if c.Options.Type == "stdio" || c.Options.Command != "" {
		c.stdioMu.Lock()
		stdout := c.stdioOutput.stdout
		stderr := c.stdioOutput.stderr
		c.stdioMu.Unlock()
		if stdout != "" || stderr != "" {
			message += "\n\nProcess output:"
			if stdout != "" {
				message += "\nSTDOUT:\n" + stdout
			}
			if stderr != "" {
				message += "\nSTDERR:\n" + stderr
			}
		}
	}
	c.Status = "error"
	c.Errors = append(c.Errors, message)
}

// ResolveCommandForPlatform 解析当前平台的命令与参数：
// 本地 Windows 上批处理脚本需要通过 cmd.exe 执行，WSL 远程不处理。
func (c *MCPConnection) ResolveCommandForPlatform(ctx context.Context, originalCommand string, originalArgs []string) (string, []string) {
	remoteName := ""
	if ide := c.ideFromExtras(); ide != nil {
		if info, err := ide.GetIdeInfo(ctx); err == nil {
			remoteName = info.RemoteName
		}
	}
	return resolveCommandForPlatformFor(runtime.GOOS, remoteName, originalCommand, originalArgs)
}

func resolveCommandForPlatformFor(goos, remoteName, originalCommand string, originalArgs []string) (string, []string) {
	isWindows := goos == "windows" || goos == "win32"
	isWindowsHostWithWslRemote := isWindows && remoteName == "wsl"
	if !isWindows || isWindowsHostWithWslRemote {
		return originalCommand, originalArgs
	}
	isBatch := false
	for _, batchCommand := range windowsBatchCommands {
		if batchCommand == originalCommand {
			isBatch = true
			break
		}
	}
	if !isBatch {
		return originalCommand, originalArgs
	}
	args := []string{"/c", originalCommand}
	args = append(args, originalArgs...)
	return "cmd.exe", args
}

// ResolveCwd 解析工作目录：file:// 转路径，绝对路径原样返回，相对路径相对工作区根。
func (c *MCPConnection) ResolveCwd(ctx context.Context, cwd string) (string, error) {
	if cwd == "" {
		return c.resolveWorkspaceCwd(ctx, "")
	}
	if strings.HasPrefix(cwd, "file://") {
		return fileURLToPath(cwd)
	}
	if strings.HasPrefix(cwd, "/") || (len(cwd) > 1 && cwd[1] == ':') {
		return cwd, nil
	}
	return c.resolveWorkspaceCwd(ctx, cwd)
}

func fileURLToPath(raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	return parsed.Path, nil
}

func (c *MCPConnection) resolveWorkspaceCwd(ctx context.Context, cwd string) (string, error) {
	ide := c.ideFromExtras()
	if ide == nil {
		return cwd, nil
	}
	target := cwd
	if target == "" {
		target = "."
	}
	resolved, err := util.ResolveRelativePathInDir(ctx, target, ide)
	if err != nil {
		return resolved, err
	}
	if strings.HasPrefix(resolved, "file://") {
		path, err := fileURLToPath(resolved)
		if err != nil {
			return "", err
		}
		return path, nil
	}
	// 远程 URI 不能作为本地 cwd，退回用户主目录。
	if strings.Contains(resolved, "://") {
		if home, err := os.UserHomeDir(); err == nil {
			return home, nil
		}
	}
	return resolved, nil
}

func (c *MCPConnection) constructStdioTransport(ctx context.Context) (MCPTransport, error) {
	env := map[string]string{}
	for _, key := range commonsEnvVars {
		if value, ok := os.LookupEnv(key); ok {
			env[key] = value
		}
	}
	for key, value := range c.Options.Env {
		env[key] = value
	}
	if pathValue, ok := os.LookupEnv("PATH"); ok {
		env["PATH"] = pathValue
		remoteName := ""
		if ide := c.ideFromExtras(); ide != nil {
			if info, err := ide.GetIdeInfo(ctx); err == nil {
				remoteName = info.RemoteName
			}
		}
		if runtime.GOOS != "windows" || remoteName == "wsl" {
			if shellPath := util.GetEnvPathFromUserShell(remoteName); shellPath != nil && *shellPath != "" && *shellPath != pathValue {
				env["PATH"] = *shellPath
			}
		}
	}
	command, args := c.ResolveCommandForPlatform(ctx, c.Options.Command, c.Options.Args)
	cwd, err := c.ResolveCwd(ctx, c.Options.Cwd)
	if err != nil {
		return nil, err
	}
	transport := &stdioTransport{
		command: command,
		args:    args,
		env:     env,
		cwd:     cwd,
		onStderr: func(chunk string) {
			c.stdioMu.Lock()
			c.stdioOutput.stderr += chunk
			c.stdioMu.Unlock()
		},
	}
	return transport, nil
}

func (c *MCPConnection) constructWebsocketTransport() (MCPTransport, error) {
	if _, err := url.Parse(c.Options.URL); err != nil {
		return nil, err
	}
	return &websocketTransport{
		endpoint: c.Options.URL,
		headers:  headersFor(c.Options.RequestOptions, c.Options.APIKey),
	}, nil
}

func (c *MCPConnection) constructSSETransport() (MCPTransport, error) {
	if _, err := url.Parse(c.Options.URL); err != nil {
		return nil, err
	}
	return &sseTransport{
		endpoint: c.Options.URL,
		headers:  headersFor(c.Options.RequestOptions, c.Options.APIKey),
		client:   newHTTPClientFor(c.Options.RequestOptions),
	}, nil
}

func (c *MCPConnection) constructHTTPTransport() (MCPTransport, error) {
	if _, err := url.Parse(c.Options.URL); err != nil {
		return nil, err
	}
	return &httpTransport{
		endpoint: c.Options.URL,
		headers:  headersFor(c.Options.RequestOptions, c.Options.APIKey),
		client:   newHTTPClientFor(c.Options.RequestOptions),
	}, nil
}

// GetResource 读取一个 MCP 资源。
func (c *MCPConnection) GetResource(ctx context.Context, uri string) (any, error) {
	if c.Client == nil {
		return nil, errors.New("MCP client not connected")
	}
	return c.Client.ReadResource(ctx, uri)
}
