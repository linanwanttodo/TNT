// /diagnostics 命令测试：缺参数、文件不存在、无插件声明、插件服务器发布诊断与本地化。
//
// 来源：extensions/cli/src/ui/commands/handlers/diagnostics.test.ts
package handlers

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/lsp"
)

type diagnosticsFixture struct {
	pluginsDir string
	workDir    string
}

func setupDiagnosticsFixture(t *testing.T) diagnosticsFixture {
	t.Helper()
	pluginsDir := t.TempDir()
	workDir := t.TempDir()
	t.Setenv("TNT_PLUGINS_DIR", pluginsDir)
	previousLocale := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() {
		_ = lsp.GetLspManager("").Dispose()
		i18n.SetLocale(previousLocale)
	})
	return diagnosticsFixture{pluginsDir: pluginsDir, workDir: workDir}
}

func (fixture diagnosticsFixture) writePlugin(t *testing.T) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("需要 node 才能启动 fake-lsp-server.mjs")
	}
	server, err := filepath.Abs(filepath.Join("..", "..", "..", "lsp", "testdata", "fake-lsp-server.mjs"))
	if err != nil {
		t.Fatalf("resolve fake lsp server: %v", err)
	}
	root := filepath.Join(fixture.pluginsDir, "cache", "acme", "voice", "1.0.0")
	if err := os.MkdirAll(filepath.Join(root, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{
		"name": "voice",
		"lspServers": map[string]any{
			"fake": map[string]any{"command": node, "args": []string{server}},
		},
	})
	if err := os.WriteFile(filepath.Join(root, ".claude-plugin", "plugin.json"), payload, 0o644); err != nil {
		t.Fatal(err)
	}
}

func (fixture diagnosticsFixture) sampleFile(t *testing.T) string {
	t.Helper()
	file := filepath.Join(fixture.workDir, "sample.ts")
	if err := os.WriteFile(file, []byte("const BAD = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestHandleDiagnostics(t *testing.T) {
	t.Run("asks for a file when none is given", func(t *testing.T) {
		setupDiagnosticsFixture(t)
		result := HandleDiagnostics(nil)
		if !strings.Contains(result.Output, "Usage: /diagnostics <file>") {
			t.Fatalf("unexpected output: %q", result.Output)
		}
	})

	t.Run("reports a file that does not exist", func(t *testing.T) {
		fixture := setupDiagnosticsFixture(t)
		result := HandleDiagnostics([]string{filepath.Join(fixture.workDir, "ghost.ts")})
		if !strings.Contains(result.Output, "No such file") {
			t.Fatalf("unexpected output: %q", result.Output)
		}
	})

	t.Run("explains when no plugin declared a language server", func(t *testing.T) {
		fixture := setupDiagnosticsFixture(t)
		result := HandleDiagnostics([]string{fixture.sampleFile(t)})
		if !strings.Contains(result.Output, "No language server is running") ||
			!strings.Contains(result.Output, "lspServers") {
			t.Fatalf("unexpected output: %q", result.Output)
		}
	})

	t.Run("prints the diagnostics a plugin server publishes", func(t *testing.T) {
		fixture := setupDiagnosticsFixture(t)
		fixture.writePlugin(t)
		file := fixture.sampleFile(t)
		result := HandleDiagnostics([]string{file})
		for _, want := range []string{"1 diagnostic(s)", "error", ":1:1", "fake diagnostic"} {
			if !strings.Contains(result.Output, want) {
				t.Fatalf("output missing %q: %q", want, result.Output)
			}
		}
	})

	t.Run("follows the selected locale", func(t *testing.T) {
		fixture := setupDiagnosticsFixture(t)
		fixture.writePlugin(t)
		file := fixture.sampleFile(t)
		previous := i18n.GetLocale()
		t.Cleanup(func() { i18n.SetLocale(previous) })
		i18n.SetLocale(i18n.LocaleZhCN)
		result := HandleDiagnostics([]string{file})
		if !strings.Contains(result.Output, "共 1 条诊断") || !strings.Contains(result.Output, "错误") {
			t.Fatalf("unexpected localized output: %q", result.Output)
		}
	})
}
