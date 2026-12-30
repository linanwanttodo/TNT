// References 工具：只读、校验 1 起始位置、缺文件与无语言服务器时的说明。
// 来源：extensions/cli/src/tools/references.test.ts
package tools_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestReferencesTool(t *testing.T) {
	referencesTool := findBuiltInTool(t, "References")
	if !referencesTool.Readonly || !referencesTool.IsBuiltIn {
		t.Fatal("References tool must be read-only and built in")
	}
	wantRequired := []string{"file_path", "line", "character"}
	if len(referencesTool.Parameters.Required) != len(wantRequired) {
		t.Fatalf("required = %v, want %v", referencesTool.Parameters.Required, wantRequired)
	}
	for i, name := range wantRequired {
		if referencesTool.Parameters.Required[i] != name {
			t.Fatalf("required = %v, want %v", referencesTool.Parameters.Required, wantRequired)
		}
	}

	t.Run("asks for a position counting from 1", func(t *testing.T) {
		result, err := referencesTool.Run(map[string]any{
			"file_path": "a.ts",
			"line":      0,
			"character": 1,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(tools.ToolResultContent(result), "counting from 1") {
			t.Fatalf("unexpected result: %v", result)
		}
	})

	t.Run("explains that no language server is configured", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "sample.ts")
		if err := os.WriteFile(target, []byte("const value = 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		result, err := referencesTool.Run(map[string]any{
			"file_path": target,
			"line":      1,
			"character": 1,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(tools.ToolResultContent(result), "No language server is configured") {
			t.Fatalf("unexpected result: %v", result)
		}
	})

	t.Run("reports a missing file instead of starting a server for it", func(t *testing.T) {
		dir := t.TempDir()
		result, err := referencesTool.Run(map[string]any{
			"file_path": filepath.Join(dir, "absent.ts"),
			"line":      1,
			"character": 1,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(tools.ToolResultContent(result), "No such file") {
			t.Fatalf("unexpected result: %v", result)
		}
	})

	// TS 通过 fake-lsp-server.mjs 插件驱动真实 LSP；Go 侧 lspManagerHook 尚未导出测试注入点。
	t.Skip("plugin-driven LSP server listing is covered by core/lsp tests; no test seam is exported for tools")
}
