// 测试语言服务器管理器：工作区隔离、插件声明启动、诊断收集与清理。
//
// 来源：extensions/cli/src/lsp/manager.test.ts
package lsp

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	corelsp "github.com/linanwanttodo/TNT/internal/core/lsp"
)

// fakeLSPServerPath 返回随测试携带的假 LSP 服务器脚本路径。
func fakeLSPServerPath(t *testing.T) string {
	t.Helper()
	absolute, err := filepath.Abs(filepath.Join("testdata", "fake-lsp-server.mjs"))
	if err != nil {
		t.Fatalf("resolve fake lsp server: %v", err)
	}
	return absolute
}

// nodeExecutable 返回运行假服务器所需的 node；缺少时跳过，与 TS 的 process.execPath 等价。
func nodeExecutable(t *testing.T) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("需要 node 才能启动 fake-lsp-server.mjs")
	}
	return node
}

// newLSPTestDirs 准备一套独立的插件目录与工作目录，并在测试结束时释放管理器与临时目录。
func newLSPTestDirs(t *testing.T) (pluginsDir, workDir string) {
	t.Helper()
	var err error
	pluginsDir, err = os.MkdirTemp("", "tnt-lsp-plugins-")
	if err != nil {
		t.Fatalf("create plugins dir: %v", err)
	}
	workDir, err = os.MkdirTemp("", "tnt-lsp-work-")
	if err != nil {
		t.Fatalf("create work dir: %v", err)
	}
	t.Setenv("TNT_PLUGINS_DIR", pluginsDir)
	t.Cleanup(func() {
		corelsp.GetLspManager(workDir).Dispose()
		for _, dir := range []string{pluginsDir, workDir} {
			if leftover := removeTreeWithinBudget(dir); leftover != nil {
				t.Logf("language server shutdown cleanup left %s: %v", dir, leftover)
			}
		}
	})
	return pluginsDir, workDir
}

// writePlugin 按缓存布局写入一个声明了 lspServers 的插件清单。
func writePlugin(t *testing.T, pluginsDir string, lspServers any) {
	t.Helper()
	root := filepath.Join(pluginsDir, "cache", "acme", "voice", "1.0.0")
	dir := filepath.Join(root, ".claude-plugin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir plugin dir: %v", err)
	}
	payload, err := json.Marshal(map[string]any{"name": "voice", "lspServers": lspServers})
	if err != nil {
		t.Fatalf("marshal plugin manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), payload, 0o644); err != nil {
		t.Fatalf("write plugin manifest: %v", err)
	}
}

// fileToCheck 在工作目录里写入一个待检查的文件并返回其路径。
func fileToCheck(t *testing.T, workDir, name, content string) string {
	t.Helper()
	if name == "" {
		name = "sample.ts"
	}
	if content == "" {
		content = "const BAD = 1\n"
	}
	file := filepath.Join(workDir, name)
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatalf("write sample file: %v", err)
	}
	return file
}

func TestKeepsLanguageServerStateIsolatedByWorkspace(t *testing.T) {
	_, workDir := newLSPTestDirs(t)
	other := t.TempDir()
	t.Cleanup(func() {
		corelsp.GetLspManager(other).Dispose()
	})

	if corelsp.GetLspManager(workDir) != corelsp.GetLspManager(workDir) {
		t.Fatal("同一工作区应复用同一个管理器实例")
	}
	if corelsp.GetLspManager(workDir) == corelsp.GetLspManager(other) {
		t.Fatal("不同工作区不应共用管理器实例")
	}
}

func TestStartsServerDeclaredByPlugin(t *testing.T) {
	node := nodeExecutable(t)
	pluginsDir, workDir := newLSPTestDirs(t)
	writePlugin(t, pluginsDir, map[string]any{
		"fake": map[string]any{"command": node, "args": []string{fakeLSPServerPath(t)}},
	})

	count, err := corelsp.GetLspManager(workDir).EnsureStarted(workDir, "")
	if err != nil {
		t.Fatalf("ensure started: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected 1 server, got %d", count)
	}
	running := corelsp.GetLspManager(workDir).RunningServers()
	if len(running) != 1 || running[0] != "voice-fake" {
		t.Fatalf("expected [voice-fake], got %v", running)
	}
}

func TestStartsNothingWhenNoPluginDeclaresServer(t *testing.T) {
	_, workDir := newLSPTestDirs(t)

	count, err := corelsp.GetLspManager(workDir).EnsureStarted(workDir, "")
	if err != nil {
		t.Fatalf("ensure started: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 servers, got %d", count)
	}
	if running := corelsp.GetLspManager(workDir).RunningServers(); len(running) != 0 {
		t.Fatalf("expected no running servers, got %v", running)
	}
}

func TestSkipsEntryWithoutUsableCommand(t *testing.T) {
	pluginsDir, workDir := newLSPTestDirs(t)
	writePlugin(t, pluginsDir, map[string]any{
		"broken": map[string]any{"args": []string{"--nope"}},
	})

	count, err := corelsp.GetLspManager(workDir).EnsureStarted(workDir, "")
	if err != nil {
		t.Fatalf("ensure started: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 servers, got %d", count)
	}
}

func TestSkipsServerThatCannotStart(t *testing.T) {
	pluginsDir, workDir := newLSPTestDirs(t)
	writePlugin(t, pluginsDir, map[string]any{
		"dead": map[string]any{"command": "definitely-not-a-real-lsp-binary"},
	})

	count, err := corelsp.GetLspManager(workDir).EnsureStarted(workDir, "")
	if err != nil {
		t.Fatalf("ensure started: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 servers, got %d", count)
	}
}

func TestCollectDiagnosticsReturnsPublishedDiagnostics(t *testing.T) {
	node := nodeExecutable(t)
	pluginsDir, workDir := newLSPTestDirs(t)
	writePlugin(t, pluginsDir, map[string]any{
		"fake": map[string]any{"command": node, "args": []string{fakeLSPServerPath(t)}},
	})
	if _, err := corelsp.GetLspManager(workDir).EnsureStarted(workDir, ""); err != nil {
		t.Fatalf("ensure started: %v", err)
	}

	diagnostics, err := corelsp.GetLspManager(workDir).CollectDiagnostics(fileToCheck(t, workDir, "", ""))
	if err != nil {
		t.Fatalf("collect diagnostics: %v", err)
	}
	if len(diagnostics) != 1 {
		t.Fatalf("expected 1 diagnostic, got %d", len(diagnostics))
	}
	if !strings.Contains(diagnostics[0].Message, "fake diagnostic") {
		t.Fatalf("unexpected diagnostic message: %q", diagnostics[0].Message)
	}
	if diagnostics[0].Severity == nil || *diagnostics[0].Severity != 1 {
		t.Fatalf("expected severity 1, got %v", diagnostics[0].Severity)
	}
}

func TestClearsDiagnosticsWhenNewTextIsClean(t *testing.T) {
	node := nodeExecutable(t)
	pluginsDir, workDir := newLSPTestDirs(t)
	writePlugin(t, pluginsDir, map[string]any{
		"fake": map[string]any{"command": node, "args": []string{fakeLSPServerPath(t)}},
	})
	if _, err := corelsp.GetLspManager(workDir).EnsureStarted(workDir, ""); err != nil {
		t.Fatalf("ensure started: %v", err)
	}
	file := fileToCheck(t, workDir, "", "")
	first, err := corelsp.GetLspManager(workDir).CollectDiagnostics(file)
	if err != nil {
		t.Fatalf("collect diagnostics: %v", err)
	}
	if len(first) != 1 {
		t.Fatalf("expected 1 diagnostic, got %d", len(first))
	}

	if err := os.WriteFile(file, []byte("const fine = 1\n"), 0o644); err != nil {
		t.Fatalf("rewrite sample file: %v", err)
	}
	after, err := corelsp.GetLspManager(workDir).CollectDiagnostics(file)
	if err != nil {
		t.Fatalf("collect diagnostics: %v", err)
	}
	if len(after) != 0 {
		t.Fatalf("expected no diagnostics, got %d", len(after))
	}
}

func TestCollectDiagnosticsReturnsNothingWhenNoServerRunning(t *testing.T) {
	_, workDir := newLSPTestDirs(t)

	diagnostics, err := corelsp.GetLspManager(workDir).CollectDiagnostics(fileToCheck(t, workDir, "", ""))
	if err != nil {
		t.Fatalf("collect diagnostics: %v", err)
	}
	if len(diagnostics) != 0 {
		t.Fatalf("expected no diagnostics, got %d", len(diagnostics))
	}
}

func TestCollectDiagnosticsReturnsNothingForMissingFile(t *testing.T) {
	node := nodeExecutable(t)
	pluginsDir, workDir := newLSPTestDirs(t)
	writePlugin(t, pluginsDir, map[string]any{
		"fake": map[string]any{"command": node, "args": []string{fakeLSPServerPath(t)}},
	})
	if _, err := corelsp.GetLspManager(workDir).EnsureStarted(workDir, ""); err != nil {
		t.Fatalf("ensure started: %v", err)
	}

	diagnostics, err := corelsp.GetLspManager(workDir).CollectDiagnostics(filepath.Join(workDir, "missing.ts"))
	if err != nil {
		t.Fatalf("collect diagnostics: %v", err)
	}
	if len(diagnostics) != 0 {
		t.Fatalf("expected no diagnostics, got %d", len(diagnostics))
	}
}
