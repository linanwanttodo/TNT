// MCP 传输构建：SSE / streamable HTTP / stdio 三种传输，统一 HTTP 出站校验与
// TLS 选项、请求头与进程 stderr 收集。
//
// 来源：core/services/mcpTransports.ts
package services

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	contextmcp "github.com/linanwanttodo/TNT/internal/core/context/mcp"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MCPTransport 是传输层的统一接口（与 context/mcp 兼容）。
type MCPTransport = contextmcp.MCPTransport

func mcpTransportHeaders(serverConfig *MCPServerConfig, apiKey string) map[string]string {
	headers := map[string]string{}
	if serverConfig.RequestOptions != nil {
		for key, value := range serverConfig.RequestOptions.Headers {
			headers[key] = value
		}
	}
	if apiKey != "" {
		headers["Authorization"] = "Bearer " + apiKey
	}
	return headers
}

func mcpTransportHTTPClient(serverConfig *MCPServerConfig) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if serverConfig.RequestOptions != nil && serverConfig.RequestOptions.VerifySsl != nil && !*serverConfig.RequestOptions.VerifySsl {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	return &http.Client{Transport: transport, Timeout: 0}
}

// HTTPMCPTransport 是 streamable HTTP / SSE 共用的简单 JSON-RPC 传输。
type HTTPMCPTransport struct {
	endpoint string
	headers  map[string]string
	client   *http.Client
	onMsg    func([]byte)
	onClose  func(error)
}

func (t *HTTPMCPTransport) Start(_ context.Context, onMessage func([]byte), onClose func(error)) error {
	t.onMsg = onMessage
	t.onClose = onClose
	return nil
}

func (t *HTTPMCPTransport) Send(ctx context.Context, raw []byte) error {
	if _, err := util.AssertConfiguredHTTPURL(t.endpoint); err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, strings.NewReader(string(raw)))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	for key, value := range t.headers {
		request.Header.Set(key, value)
	}
	response, err := t.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode >= 400 {
		_, _ = io.Copy(io.Discard, response.Body)
		return &MCPTransportError{Code: response.StatusCode, Message: fmt.Sprintf("HTTP %d %s", response.StatusCode, response.Status)}
	}
	if strings.Contains(response.Header.Get("Content-Type"), "text/event-stream") {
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

func (t *HTTPMCPTransport) Close() error { return nil }

// ConstructSseTransport 构造 SSE 传输。
func ConstructSseTransport(serverConfig *MCPServerConfig, apiKey string) MCPTransport {
	return &HTTPMCPTransport{
		endpoint: serverConfig.URL,
		headers:  mcpTransportHeaders(serverConfig, apiKey),
		client:   mcpTransportHTTPClient(serverConfig),
	}
}

// ConstructHttpTransport 构造 streamable HTTP 传输。
func ConstructHttpTransport(serverConfig *MCPServerConfig, apiKey string) MCPTransport {
	return &HTTPMCPTransport{
		endpoint: serverConfig.URL,
		headers:  mcpTransportHeaders(serverConfig, apiKey),
		client:   mcpTransportHTTPClient(serverConfig),
	}
}

// StdioMCPTransport 是子进程 stdin/stdout JSON-RPC 传输。
type StdioMCPTransport struct {
	serverConfig *MCPServerConfig
	connection   *MCPConnectionInfo
	mu           sync.Mutex
	cmd          *exec.Cmd
	stdin        io.WriteCloser
	onMsg        func([]byte)
	closed       bool
}

func (t *StdioMCPTransport) Start(ctx context.Context, onMessage func([]byte), onClose func(error)) error {
	t.onMsg = onMessage
	envMap := map[string]string{}
	if t.serverConfig.Env != nil {
		for key, value := range t.serverConfig.Env {
			envMap[key] = value
		}
	}
	for _, entry := range os.Environ() {
		if index := strings.IndexByte(entry, '='); index > 0 {
			key := entry[:index]
			value := entry[index+1:]
			if _, exists := envMap[key]; !exists && value != "" {
				envMap[key] = value
			}
		}
	}
	env := make([]string, 0, len(envMap))
	for key, value := range envMap {
		env = append(env, key+"="+value)
	}
	cmd := exec.CommandContext(ctx, t.serverConfig.Command, t.serverConfig.Args...)
	cmd.Dir = t.serverConfig.Cwd
	cmd.Env = env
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
		return err
	}
	t.mu.Lock()
	t.cmd = cmd
	t.stdin = stdin
	t.mu.Unlock()
	go func() {
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
		for scanner.Scan() {
			if onMessage != nil {
				onMessage([]byte(scanner.Bytes()))
			}
		}
		if onClose != nil {
			onClose(scanner.Err())
		}
	}()
	go func() {
		scanner := bufio.NewScanner(stderr)
		scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
		for scanner.Scan() {
			text := strings.TrimSpace(scanner.Text())
			if text != "" && t.connection != nil {
				t.connection.Warnings = append(t.connection.Warnings, text)
			}
		}
	}()
	return nil
}

func (t *StdioMCPTransport) Send(_ context.Context, raw []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stdin == nil {
		return fmt.Errorf("stdio transport not started")
	}
	_, err := t.stdin.Write(append(raw, '\n'))
	return err
}

func (t *StdioMCPTransport) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil
	}
	t.closed = true
	if t.stdin != nil {
		_ = t.stdin.Close()
	}
	if t.cmd != nil && t.cmd.Process != nil {
		_ = t.cmd.Process.Kill()
	}
	return nil
}

// ConstructStdioTransport 构造 stdio 传输，stderr 行记入连接 warnings。
func ConstructStdioTransport(serverConfig *MCPServerConfig, connection *MCPConnectionInfo) MCPTransport {
	return &StdioMCPTransport{serverConfig: serverConfig, connection: connection}
}

var _ = time.Second
