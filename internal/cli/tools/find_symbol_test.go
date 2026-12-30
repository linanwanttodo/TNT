// 文件用途：FindSymbol 工具测试：参数契约、无服务器说明、服务器位置输出、无命中和本地声明索引回退。
//
// 来源：extensions/cli/src/tools/findSymbol.test.ts
package tools_test

import (
	"os"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestT247FindSymbolTool(t *testing.T) {
	tool := tools.FindSymbolTool

	t.Run("is read-only and asks for a query", func(t *testing.T) {
		if !tool.Readonly || !tool.IsBuiltIn {
			t.Fatal("FindSymbol should be read-only and built in")
		}
		if len(tool.Parameters.Required) != 1 || tool.Parameters.Required[0] != "query" {
			t.Fatalf("required = %v", tool.Parameters.Required)
		}
	})

	t.Run("asks for a query when none is given", func(t *testing.T) {
		if result := t247RunTool(t, tool, map[string]any{"query": "  "}); !strings.Contains(result, "query") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("explains that no language server is configured", func(t *testing.T) {
		t247LspSetup(t)
		result := t247RunTool(t, tool, map[string]any{"query": "knownSymbol"})
		if !strings.Contains(result, "No language server is configured") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("reports the location a server returns", func(t *testing.T) {
		pluginsDir, _ := t247LspSetup(t)
		t247WriteLspPlugin(t, pluginsDir)
		result := t247RunTool(t, tool, map[string]any{"query": "knownSymbol"})
		if !strings.Contains(result, "1 symbol(s)") || !strings.Contains(result, "function knownSymbol") || !strings.Contains(result, ":5:3") {
			t.Fatalf("result = %q", result)
		}
		if strings.Contains(result, "file:///workspace") {
			t.Fatalf("result leaked a file URI: %q", result)
		}
	})

	t.Run("says so when nothing matches", func(t *testing.T) {
		pluginsDir, _ := t247LspSetup(t)
		t247WriteLspPlugin(t, pluginsDir)
		result := t247RunTool(t, tool, map[string]any{"query": "absent"})
		if !strings.Contains(result, `No symbol matched "absent"`) {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("answers from the local declaration index when no server is configured", func(t *testing.T) {
		workDir := t.TempDir()
		t.Chdir(workDir)
		if err := os.WriteFile(filepathJoin(workDir, "sample.ts"), []byte("export function knownSymbol() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		previous := tools.LookupLocalSymbols
		tools.LookupLocalSymbols = func(root, query string) []tools.SymbolIndexHit {
			if query == "knownSymbol" {
				return []tools.SymbolIndexHit{{Path: "sample.ts", Line: 1, Kind: "function_declaration", Name: "knownSymbol"}}
			}
			return nil
		}
		t.Cleanup(func() { tools.LookupLocalSymbols = previous })

		result := t247RunTool(t, tool, map[string]any{"query": "knownSymbol"})
		for _, want := range []string{"local tree-sitter declaration index", "sample.ts:1", "function_declaration knownSymbol"} {
			if !strings.Contains(result, want) {
				t.Fatalf("result %q missing %q", result, want)
			}
		}
		if strings.Contains(result, "has no match") {
			t.Fatalf("result should not claim no match: %q", result)
		}
	})

	t.Run("falls back to the local index when the server has no match", func(t *testing.T) {
		pluginsDir, workDir := t247LspSetup(t)
		t247WriteLspPlugin(t, pluginsDir)
		t.Chdir(workDir)
		if err := os.WriteFile(filepathJoin(workDir, "sample.ts"), []byte("export function absent() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		previous := tools.LookupLocalSymbols
		tools.LookupLocalSymbols = func(root, query string) []tools.SymbolIndexHit {
			if query == "absent" {
				return []tools.SymbolIndexHit{{Path: "sample.ts", Line: 1, Kind: "function_declaration", Name: "absent"}}
			}
			return nil
		}
		t.Cleanup(func() { tools.LookupLocalSymbols = previous })

		result := t247RunTool(t, tool, map[string]any{"query": "absent"})
		if !strings.Contains(result, "language server had no match") || !strings.Contains(result, "sample.ts:1") {
			t.Fatalf("result = %q", result)
		}
	})
}
