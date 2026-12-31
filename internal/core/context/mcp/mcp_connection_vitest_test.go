// MCP 连接测试（移植自 vitest）。
//
// 来源：core/context/mcp/MCPConnection.vitest.ts
package mcp

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	yaml "github.com/linanwanttodo/TNT/internal/core/config/yaml"
)

type fakeMCPClient struct {
	connectErr    error
	capabilities  *MCPServerCapabilities
	resources     []core.MCPResource
	tools         []core.MCPTool
	prompts       []core.MCPPrompt
	connectDelay  time.Duration
	connectCalled bool
	closed        bool
}

func (f *fakeMCPClient) Close() error {
	f.closed = true
	return nil
}

func (f *fakeMCPClient) Connect(ctx context.Context, transport MCPTransport) error {
	f.connectCalled = true
	if f.connectDelay > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(f.connectDelay):
		}
	}
	return f.connectErr
}

func (f *fakeMCPClient) GetServerCapabilities() *MCPServerCapabilities { return f.capabilities }

func (f *fakeMCPClient) ListResources(ctx context.Context) ([]core.MCPResource, error) {
	return f.resources, nil
}

func (f *fakeMCPClient) ListResourceTemplates(ctx context.Context) ([]core.MCPResourceTemplate, error) {
	return []core.MCPResourceTemplate{}, nil
}

func (f *fakeMCPClient) ListTools(ctx context.Context) ([]core.MCPTool, error) {
	return f.tools, nil
}

func (f *fakeMCPClient) ListPrompts(ctx context.Context) ([]core.MCPPrompt, error) {
	return f.prompts, nil
}

func (f *fakeMCPClient) ReadResource(ctx context.Context, uri string) (any, error) {
	return nil, nil
}

func (f *fakeMCPClient) GetPrompt(ctx context.Context, name string, args map[string]string) (any, error) {
	return nil, nil
}

// fakeIDE 只实现本测试用到的方法，其余方法靠嵌入接口占位。
type fakeIDE struct {
	core.IDE
	workspaceDirs []string
	fileExists    bool
	ideInfo       core.IdeInfo
	openedURLs    []string
}

func (f *fakeIDE) GetWorkspaceDirs(ctx context.Context) ([]string, error) {
	return f.workspaceDirs, nil
}

func (f *fakeIDE) FileExists(ctx context.Context, fileURI string) (bool, error) {
	return f.fileExists, nil
}

func (f *fakeIDE) GetIdeInfo(ctx context.Context) (core.IdeInfo, error) {
	return f.ideInfo, nil
}

func (f *fakeIDE) OpenURL(ctx context.Context, url string) error {
	f.openedURLs = append(f.openedURLs, url)
	return nil
}

func TestMCPConnectionConstructorStatus(t *testing.T) {
	options := yaml.InternalMcpOptions{
		Name:    "test-mcp",
		ID:      "test-id",
		Type:    "stdio",
		Command: "test-cmd",
		Args:    []string{"--test"},
		Env:     map[string]string{"TEST": "true"},
	}
	conn := NewMCPConnection(options, nil)
	if conn.Status != "not-connected" {
		t.Fatalf("status = %s, want not-connected", conn.Status)
	}
	if conn.Options.Type != "stdio" || conn.Options.Command != "test-cmd" {
		t.Fatalf("options not preserved: %+v", conn.Options)
	}
}

func TestMCPConnectionConstructorVariants(t *testing.T) {
	conns := []*MCPConnection{
		NewMCPConnection(yaml.InternalMcpOptions{Name: "test-mcp", ID: "test-id", Type: "stdio", Command: "test-cmd", Cwd: "/path/to/working/directory"}, nil),
		NewMCPConnection(yaml.InternalMcpOptions{Name: "test-mcp", ID: "test-id", Type: "websocket", URL: "ws://test.com"}, nil),
		NewMCPConnection(yaml.InternalMcpOptions{Name: "test-mcp", ID: "test-id", Type: "sse", URL: "http://test.com/events"}, nil),
		NewMCPConnection(yaml.InternalMcpOptions{
			Name: "test-mcp", ID: "test-id", Type: "sse", URL: "http://test.com/events",
			RequestOptions: &core.RequestOptions{Headers: map[string]string{"Authorization": "Bearer token123"}},
		}, nil),
	}
	for index, conn := range conns {
		if conn.Status != "not-connected" {
			t.Fatalf("conn[%d] status = %s", index, conn.Status)
		}
	}
}

func TestMCPConnectionInvalidTransportType(t *testing.T) {
	conn := NewMCPConnection(yaml.InternalMcpOptions{
		Name: "test-mcp",
		ID:   "test-id",
		Type: "invalid",
		URL:  "",
	}, nil)
	if err := conn.ConnectClient(context.Background(), false, context.Background()); err != nil {
		t.Fatalf("ConnectClient returned error: %v", err)
	}
	if conn.Status != "error" {
		t.Fatalf("status = %s, want error", conn.Status)
	}
	if len(conn.Errors) == 0 || !strings.Contains(conn.Errors[0], "Unsupported transport type: invalid") {
		t.Fatalf("errors = %v, want Unsupported transport type", conn.Errors)
	}
}

func TestMCPConnectionGetStatus(t *testing.T) {
	options := yaml.InternalMcpOptions{
		Name:    "test-mcp",
		ID:      "test-id",
		Type:    "stdio",
		Command: "test",
		Args:    []string{},
	}
	conn := NewMCPConnection(options, nil)
	status := conn.GetStatus()
	if status.Status != "not-connected" {
		t.Fatalf("status = %s", status.Status)
	}
	if len(status.Errors) != 0 || len(status.Infos) != 0 || status.IsProtectedResource ||
		len(status.Prompts) != 0 || len(status.Resources) != 0 || len(status.ResourceTemplates) != 0 ||
		len(status.Tools) != 0 {
		t.Fatalf("unexpected status payload: %+v", status)
	}
	if status.Name != "test-mcp" || status.ID != "test-id" || status.Command != "test" {
		t.Fatalf("transport options not carried: %+v", status.TransportOptions)
	}
}

func TestMCPConnectionResolveCwd(t *testing.T) {
	baseOptions := yaml.InternalMcpOptions{Name: "test-mcp", ID: "test-id", Type: "stdio", Command: "test-cmd"}

	conn := NewMCPConnection(baseOptions, nil)
	resolved, err := conn.ResolveCwd(context.Background(), "/tmp/project")
	if err != nil || resolved != "/tmp/project" {
		t.Fatalf("absolute cwd = %q, %v", resolved, err)
	}

	ide := &fakeIDE{workspaceDirs: []string{"file:///workspace"}, fileExists: true}
	conn = NewMCPConnection(baseOptions, &MCPExtras{IDE: ide})
	resolved, err = conn.ResolveCwd(context.Background(), "src")
	if err != nil || resolved != "/workspace/src" {
		t.Fatalf("relative cwd = %q, %v", resolved, err)
	}

	remoteIDE := &fakeIDE{workspaceDirs: []string{"vscode-remote://ssh-remote+192.168.137.2/home/user/project"}, fileExists: true}
	conn = NewMCPConnection(baseOptions, &MCPExtras{IDE: remoteIDE})
	resolved, err = conn.ResolveCwd(context.Background(), "src")
	if err != nil {
		t.Fatalf("remote cwd error: %v", err)
	}
	home, _ := os.UserHomeDir()
	if resolved != home {
		t.Fatalf("remote cwd = %q, want homedir %q", resolved, home)
	}
}

func TestMCPConnectionConnectSuccess(t *testing.T) {
	options := yaml.InternalMcpOptions{Name: "test-mcp", ID: "test-id", Type: "stdio", Command: "test-cmd"}
	conn := NewMCPConnection(options, nil)
	conn.Client = &fakeMCPClient{
		capabilities: &MCPServerCapabilities{Raw: map[string]any{
			"resources": map[string]any{},
			"tools":     map[string]any{},
			"prompts":   map[string]any{},
		}},
		resources: []core.MCPResource{{Name: "test-resource", URI: "test-uri"}},
		tools:     []core.MCPTool{{Name: "test-tool"}},
		prompts:   []core.MCPPrompt{{Name: "test-prompt"}},
	}
	if err := conn.ConnectClient(context.Background(), false, context.Background()); err != nil {
		t.Fatalf("ConnectClient: %v", err)
	}
	if conn.Status != "connected" {
		t.Fatalf("status = %s, want connected", conn.Status)
	}
	if len(conn.Resources) != 1 || len(conn.Tools) != 1 || len(conn.Prompts) != 1 {
		t.Fatalf("unexpected capabilities: resources=%d tools=%d prompts=%d", len(conn.Resources), len(conn.Tools), len(conn.Prompts))
	}
	if !conn.Client.(*fakeMCPClient).connectCalled {
		t.Fatalf("connect was not called")
	}
}

func TestMCPConnectionCustomTimeout(t *testing.T) {
	options := yaml.InternalMcpOptions{Name: "test-mcp", ID: "test-id", Type: "stdio", Command: "test-cmd", Timeout: 1500}
	conn := NewMCPConnection(options, nil)
	fake := &fakeMCPClient{
		capabilities: &MCPServerCapabilities{Raw: map[string]any{"tools": map[string]any{}}},
		connectDelay: 50 * time.Millisecond,
	}
	conn.Client = fake
	if err := conn.ConnectClient(context.Background(), false, context.Background()); err != nil {
		t.Fatalf("ConnectClient: %v", err)
	}
	if conn.Status != "connected" || !fake.connectCalled {
		t.Fatalf("status = %s connectCalled = %v", conn.Status, fake.connectCalled)
	}
}

func TestMCPConnectionTimeout(t *testing.T) {
	options := yaml.InternalMcpOptions{Name: "test-mcp", ID: "test-id", Type: "stdio", Command: "test-cmd", Timeout: 20}
	conn := NewMCPConnection(options, nil)
	conn.Client = &fakeMCPClient{connectDelay: 200 * time.Millisecond}
	if err := conn.ConnectClient(context.Background(), false, context.Background()); err != nil {
		t.Fatalf("ConnectClient: %v", err)
	}
	if conn.Status != "error" {
		t.Fatalf("status = %s, want error", conn.Status)
	}
	if len(conn.Errors) == 0 || !strings.Contains(conn.Errors[0], "Failed to connect") {
		t.Fatalf("errors = %v, want Failed to connect", conn.Errors)
	}
}

func TestMCPConnectionAlreadyConnected(t *testing.T) {
	options := yaml.InternalMcpOptions{Name: "test-mcp", ID: "test-id", Type: "stdio", Command: "test-cmd"}
	conn := NewMCPConnection(options, nil)
	conn.Status = "connected"
	fake := &fakeMCPClient{}
	conn.Client = fake
	if err := conn.ConnectClient(context.Background(), false, context.Background()); err != nil {
		t.Fatalf("ConnectClient: %v", err)
	}
	if fake.connectCalled || conn.Status != "connected" {
		t.Fatalf("already connected status=%s connectCalled=%v", conn.Status, fake.connectCalled)
	}
}

func TestMCPConnectionTransportError(t *testing.T) {
	options := yaml.InternalMcpOptions{Name: "test-mcp", ID: "test-id", Type: "stdio", Command: "test-cmd"}
	conn := NewMCPConnection(options, nil)
	fake := &fakeMCPClient{connectErr: errors.New("spawn test-cmd ENOENT")}
	conn.Client = fake
	if err := conn.ConnectClient(context.Background(), false, context.Background()); err != nil {
		t.Fatalf("ConnectClient: %v", err)
	}
	if conn.Status != "error" {
		t.Fatalf("status = %s, want error", conn.Status)
	}
	if len(conn.Errors) == 0 || !strings.Contains(conn.Errors[0], `command "test-cmd" not found`) {
		t.Fatalf("errors = %v, want command not found", conn.Errors)
	}
	if !fake.connectCalled {
		t.Fatalf("connect was not called")
	}
}

func TestMCPResolveCommandForPlatform(t *testing.T) {
	// Windows 宿主连 WSL 远程：不包 cmd.exe。
	command, args := resolveCommandForPlatformFor("win32", "wsl", "npx", []string{"-y", "test"})
	if command != "npx" || len(args) != 2 || args[0] != "-y" {
		t.Fatalf("wsl: %s %v", command, args)
	}
	// 本地 Windows：批处理命令需要 cmd.exe。
	command, args = resolveCommandForPlatformFor("win32", "", "npx", []string{"-y", "test"})
	if command != "cmd.exe" || len(args) != 4 || args[0] != "/c" || args[1] != "npx" {
		t.Fatalf("win32 local: %s %v", command, args)
	}
	// Linux 永不包裹。
	command, args = resolveCommandForPlatformFor("linux", "", "npx", []string{"-y", "test"})
	if command != "npx" || len(args) != 2 {
		t.Fatalf("linux: %s %v", command, args)
	}
	// Windows 上的非批处理命令不包裹。
	command, args = resolveCommandForPlatformFor("win32", "", "python", []string{"script.py"})
	if command != "python" || len(args) != 1 || args[0] != "script.py" {
		t.Fatalf("win32 non-batch: %s %v", command, args)
	}
}
