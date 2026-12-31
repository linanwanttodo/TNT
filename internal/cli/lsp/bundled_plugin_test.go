// 文件用途：语言服务器插件与管理器协作的集成测试：空声明不启动、按文件语言只启动
// 对应服务器、根标记缺失不启动、重名声明只启动一次、空闲回收后按需重启、`/lsp`
// 状态快照与无服务器时的引导文案。
// 来源：extensions/cli/src/lsp/bundledPlugin.test.ts
package lsp

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	corelsp "github.com/linanwanttodo/TNT/internal/core/lsp"
	coretest "github.com/linanwanttodo/TNT/internal/core/test"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

var errFakeClientClosed = errors.New("language server client is closed")

// fakeClient 是 LspClient 的替身：文本含 BAD 时发布一条诊断。
type fakeClient struct {
	mu            sync.Mutex
	closed        bool
	onDiagnostics func(uri string, diagnostics []any)
	texts         map[string]string
}

func (f *fakeClient) OpenOrUpdate(filePath, text string) {
	f.mu.Lock()
	if f.texts == nil {
		f.texts = map[string]string{}
	}
	f.texts[filePath] = text
	closed := f.closed
	f.mu.Unlock()
	if closed || f.onDiagnostics == nil {
		return
	}
	diagnostics := []any{}
	if strings.Contains(text, "BAD") {
		diagnostics = append(diagnostics, map[string]any{
			"message": "fake diagnostic for " + filePath,
			"range": map[string]any{
				"start": map[string]any{"line": float64(0), "character": float64(0)},
				"end":   map[string]any{"line": float64(0), "character": float64(1)},
			},
			"severity": float64(1),
			"source":   "fake-lsp",
		})
	}
	uri := util.LocalPathToUri(filePath)
	f.onDiagnostics(uri, diagnostics)
}

func (f *fakeClient) Request(method string, params any) (any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil, errFakeClientClosed
	}
	return nil, nil
}

func (f *fakeClient) Dispose() error {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	return nil
}

func (f *fakeClient) KillNow() {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
}

type lspFixture struct {
	workDir string
	mu      sync.Mutex
	clients map[string]*fakeClient
	started []string
}

func newLspFixture(t *testing.T) *lspFixture {
	t.Helper()
	fixture := &lspFixture{
		workDir: t.TempDir(),
		clients: map[string]*fakeClient{},
	}
	previousLoader := corelsp.LoadDeclaredLspServers
	previousStarter := corelsp.LspClientStarter
	t.Cleanup(func() {
		corelsp.LoadDeclaredLspServers = previousLoader
		corelsp.LspClientStarter = previousStarter
	})
	corelsp.LspClientStarter = func(declaration corelsp.LspServerDeclaration, command, rootPath string, onDiagnostics func(uri string, diagnostics []any), onServerError func(message string)) (corelsp.LspClientHandle, error) {
		client := &fakeClient{onDiagnostics: onDiagnostics}
		fixture.mu.Lock()
		fixture.clients[declaration.Command] = client
		fixture.started = append(fixture.started, declaration.Command)
		fixture.mu.Unlock()
		return client, nil
	}
	return fixture
}

func (f *lspFixture) workspaceFile(t *testing.T, name, content string) string {
	t.Helper()
	file := filepath.Join(f.workDir, name)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return file
}

func (f *lspFixture) fakeBin(t *testing.T, name string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		exe, err := os.Executable()
		if err != nil {
			t.Fatalf("executable: %v", err)
		}
		return exe
	}
	path := filepath.Join(f.workDir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake bin: %v", err)
	}
	return path
}

func installDeclarations(t *testing.T, fixture *lspFixture, servers []corelsp.DeclaredLspServer) {
	t.Helper()
	previous := corelsp.LoadDeclaredLspServers
	corelsp.LoadDeclaredLspServers = func() []corelsp.DeclaredLspServer { return servers }
	t.Cleanup(func() { corelsp.LoadDeclaredLspServers = previous })
}

func TestBundledLspStartsNothingWithoutPlugin(t *testing.T) {
	fixture := newLspFixture(t)
	installDeclarations(t, fixture, nil)
	fixture.workspaceFile(t, "tsconfig.json", "{}")
	tsFile := fixture.workspaceFile(t, "a.ts", "const a = 1;\n")
	manager := corelsp.NewLspManager(0)

	count, err := manager.EnsureStarted(fixture.workDir, tsFile)
	if err != nil {
		t.Fatalf("ensureStarted: %v", err)
	}
	if count != 0 {
		t.Fatalf("count = %d, want 0", count)
	}
	if running := manager.RunningServers(); len(running) != 0 {
		t.Fatalf("running = %v", running)
	}
}

func TestBundledLspStartsOnlyServerForRequestedLanguage(t *testing.T) {
	fixture := newLspFixture(t)
	tsCommand := fixture.fakeBin(t, "ts-server")
	pyCommand := fixture.fakeBin(t, "py-server")
	installDeclarations(t, fixture, []corelsp.DeclaredLspServer{
		{
			Name:   "lsp-typescript-language-server",
			Plugin: "lsp",
			Config: map[string]any{
				"command":             tsCommand,
				"args":                []any{},
				"extensionToLanguage": map[string]any{".ts": "typescript"},
				"rootMarkers":         []any{"tsconfig.json"},
			},
		},
		{
			Name:   "lsp-pyright",
			Plugin: "lsp",
			Config: map[string]any{
				"command":             pyCommand,
				"args":                []any{},
				"extensionToLanguage": map[string]any{".py": "python"},
				"rootMarkers":         []any{"pyproject.toml"},
			},
		},
	})
	fixture.workspaceFile(t, "tsconfig.json", "{}")
	fixture.workspaceFile(t, "pyproject.toml", "")
	tsFile := fixture.workspaceFile(t, "a.ts", "const a = 1;\n")
	pyFile := fixture.workspaceFile(t, "a.py", "x = 1\n")

	manager := corelsp.NewLspManager(0)
	first, err := manager.EnsureStarted(fixture.workDir, tsFile)
	if err != nil {
		t.Fatalf("ensureStarted ts: %v", err)
	}
	if first != 1 {
		t.Fatalf("first = %d, want 1", first)
	}
	if running := manager.RunningServers(); len(running) != 1 || running[0] != "lsp-typescript-language-server" {
		t.Fatalf("running = %v", running)
	}
	second, err := manager.EnsureStarted(fixture.workDir, pyFile)
	if err != nil {
		t.Fatalf("ensureStarted py: %v", err)
	}
	if second < 1 {
		t.Fatalf("second = %d, want >= 1", second)
	}
	if running := manager.RunningServers(); strings.Join(running, ",") != "lsp-pyright,lsp-typescript-language-server" {
		t.Fatalf("running = %v", running)
	}
}

func TestBundledLspSkipsServerWithMissingRootMarker(t *testing.T) {
	fixture := newLspFixture(t)
	pyCommand := fixture.fakeBin(t, "py-server")
	installDeclarations(t, fixture, []corelsp.DeclaredLspServer{{
		Name:   "lsp-pyright",
		Plugin: "lsp",
		Config: map[string]any{
			"command":             pyCommand,
			"args":                []any{},
			"extensionToLanguage": map[string]any{".py": "python"},
			"rootMarkers":         []any{"pyproject.toml"},
		},
	}})
	fixture.workspaceFile(t, "tsconfig.json", "{}")
	pyFile := fixture.workspaceFile(t, "a.py", "x = 1\n")

	manager := corelsp.NewLspManager(0)
	count, err := manager.EnsureStarted(fixture.workDir, pyFile)
	if err != nil {
		t.Fatalf("ensureStarted: %v", err)
	}
	if count != 0 {
		t.Fatalf("count = %d, want 0", count)
	}
}

func TestBundledLspCoexistsWithUserPluginAndStartsOnce(t *testing.T) {
	fixture := newLspFixture(t)
	tsCommand := fixture.fakeBin(t, "ts-server")
	fakeCommand := fixture.fakeBin(t, "fake-server")
	duplicate := map[string]any{
		"command": fakeCommand,
		"args":    []any{},
	}
	installDeclarations(t, fixture, []corelsp.DeclaredLspServer{
		{
			Name:   "lsp-typescript-language-server",
			Plugin: "lsp",
			Config: map[string]any{
				"command":             tsCommand,
				"args":                []any{},
				"extensionToLanguage": map[string]any{".ts": "typescript"},
				"rootMarkers":         []any{"tsconfig.json"},
			},
		},
		{Name: "mine-fake", Plugin: "mine", Config: duplicate},
		{Name: "mine-fake", Plugin: "mine", Config: duplicate},
	})
	fixture.workspaceFile(t, "tsconfig.json", "{}")
	tsFile := fixture.workspaceFile(t, "a.ts", "const a = 1;\n")

	manager := corelsp.NewLspManager(0)
	if _, err := manager.EnsureStarted(fixture.workDir, tsFile); err != nil {
		t.Fatalf("ensureStarted: %v", err)
	}
	running := manager.RunningServers()
	fakeCount := 0
	hasTs := false
	for _, name := range running {
		if name == "mine-fake" {
			fakeCount++
		}
		if name == "lsp-typescript-language-server" {
			hasTs = true
		}
	}
	if fakeCount != 1 {
		t.Fatalf("mine-fake started %d times, running=%v", fakeCount, running)
	}
	if !hasTs {
		t.Fatalf("expected ts server in %v", running)
	}
}

func TestBundledLspReclaimsIdleServerAndRestarts(t *testing.T) {
	fixture := newLspFixture(t)
	tsCommand := fixture.fakeBin(t, "ts-server")
	installDeclarations(t, fixture, []corelsp.DeclaredLspServer{{
		Name:   "lsp-typescript-language-server",
		Plugin: "lsp",
		Config: map[string]any{
			"command":             tsCommand,
			"args":                []any{},
			"extensionToLanguage": map[string]any{".ts": "typescript"},
			"rootMarkers":         []any{"tsconfig.json"},
		},
	}})
	fixture.workspaceFile(t, "tsconfig.json", "{}")
	tsFile := fixture.workspaceFile(t, "a.ts", "const BAD = 1;\n")

	manager := corelsp.NewLspManager(150)
	if _, err := manager.EnsureStarted(fixture.workDir, tsFile); err != nil {
		t.Fatalf("ensureStarted: %v", err)
	}
	if running := manager.RunningServers(); len(running) != 1 || running[0] != "lsp-typescript-language-server" {
		t.Fatalf("running = %v", running)
	}
	if _, err := manager.CollectDiagnostics(tsFile); err != nil {
		t.Fatalf("collectDiagnostics: %v", err)
	}

	// 空闲回收由定时器触发，轮询等到服务退出而不是固定睡一段时间。
	coretest.WaitFor(t, 5*time.Second, "空闲服务被回收", func() bool {
		return len(manager.RunningServers()) == 0
	})
	if running := manager.RunningServers(); len(running) != 0 {
		t.Fatalf("expected idle server reclaimed, running=%v", running)
	}
	reclaimed := false
	for _, server := range manager.DescribeServers(fixture.workDir) {
		if server.Name == "lsp-typescript-language-server" {
			reclaimed = server.Reclaimed
		}
	}
	if !reclaimed {
		t.Fatal("expected server to be marked reclaimed")
	}
	diagnostics, err := manager.CollectDiagnostics(tsFile)
	if err != nil {
		t.Fatalf("collectDiagnostics after reclaim: %v", err)
	}
	if len(diagnostics) == 0 {
		t.Fatal("expected diagnostics after restart")
	}
	if running := manager.RunningServers(); len(running) != 1 || running[0] != "lsp-typescript-language-server" {
		t.Fatalf("running after restart = %v", running)
	}
	_ = manager.Dispose()
}

func TestBundledLspDescribesDeclaredRunningAndMissingServers(t *testing.T) {
	fixture := newLspFixture(t)
	tsCommand := fixture.fakeBin(t, "ts-server")
	installDeclarations(t, fixture, []corelsp.DeclaredLspServer{
		{
			Name:   "lsp-typescript-language-server",
			Plugin: "lsp",
			Config: map[string]any{
				"command":             tsCommand,
				"args":                []any{},
				"extensionToLanguage": map[string]any{".ts": "typescript"},
				"rootMarkers":         []any{"tsconfig.json"},
			},
		},
		{
			Name:   "ghost",
			Plugin: "mine",
			Config: map[string]any{
				"command":     "tnt-missing-lsp-binary",
				"args":        []any{"--stdio"},
				"rootMarkers": []any{"marker.txt"},
				"installHint": "npm install -g ghost-lsp",
			},
		},
	})
	fixture.workspaceFile(t, "tsconfig.json", "{}")
	fixture.workspaceFile(t, "marker.txt", "")
	tsFile := fixture.workspaceFile(t, "a.ts", "const a = 1;\n")

	manager := corelsp.NewLspManager(0)
	before := map[string]corelsp.LspServerStatus{}
	for _, status := range manager.DescribeServers(fixture.workDir) {
		before[status.Name] = status
	}
	tsBefore := before["lsp-typescript-language-server"]
	if !tsBefore.Applicable || !tsBefore.Installed || tsBefore.Running {
		t.Errorf("unexpected ts status: %+v", tsBefore)
	}
	ghost := before["ghost"]
	if !ghost.Applicable || ghost.Installed || ghost.InstallHint != "npm install -g ghost-lsp" {
		t.Errorf("unexpected ghost status: %+v", ghost)
	}

	if _, err := manager.EnsureStarted(fixture.workDir, tsFile); err != nil {
		t.Fatalf("ensureStarted: %v", err)
	}
	after := map[string]corelsp.LspServerStatus{}
	for _, status := range manager.DescribeServers(fixture.workDir) {
		after[status.Name] = status
	}
	if !after["lsp-typescript-language-server"].Running {
		t.Errorf("ts server should be running: %+v", after["lsp-typescript-language-server"])
	}
}

func TestBundledLspGuidancePointsToBundledPlugin(t *testing.T) {
	if !strings.Contains(corelsp.NoLanguageServerGuidance, "/plugins install lsp@tnt --yes") {
		t.Errorf("guidance missing install command: %s", corelsp.NoLanguageServerGuidance)
	}
	if !strings.Contains(corelsp.NoLanguageServerGuidance, "lspServers") {
		t.Errorf("guidance missing lspServers hint: %s", corelsp.NoLanguageServerGuidance)
	}
}

func TestBundledLspPluginInstallCommand(t *testing.T) {
	// TS 侧通过 /plugins install lsp@tnt --yes 与内置 marketplace 验证安装；
	// 依赖 core/plugins 与 CLI 插件命令（batch 16/17，尚未落盘）。
	t.Skip("skip: core/plugins 与 /plugins 命令属于 batch 16/17，未落盘")
}

func TestBundledLspMarketplaceDiscoverable(t *testing.T) {
	// 依赖 core/plugins/bundledMarketplace 与 loadAllPlugins（batch 16）。
	t.Skip("skip: core/plugins/bundledMarketplace 属于 batch 16，未落盘")
}
