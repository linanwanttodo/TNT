// 文件用途：Definition 工具测试：参数契约、非法 kind、无服务器说明、定义/实现位置与缺失文件。
//
// 来源：extensions/cli/src/tools/definition.test.ts
package tools_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func TestT247DefinitionTool(t *testing.T) {
	tool := tools.DefinitionTool

	file := func(t *testing.T, workDir string) string {
		return t247WriteLspFile(t, workDir, "sample.ts", "const value = 1\n")
	}

	t.Run("is read-only and needs a position and kind", func(t *testing.T) {
		if !tool.Readonly || !tool.IsBuiltIn {
			t.Fatal("Definition should be read-only and built in")
		}
		want := []string{"file_path", "line", "character", "kind"}
		if len(tool.Parameters.Required) != len(want) {
			t.Fatalf("required = %v", tool.Parameters.Required)
		}
		for i, name := range want {
			if tool.Parameters.Required[i] != name {
				t.Fatalf("required = %v", tool.Parameters.Required)
			}
		}
	})

	t.Run("rejects a kind the protocol does not have", func(t *testing.T) {
		_, workDir := t247LspSetup(t)
		result := t247RunTool(t, tool, map[string]any{
			"file_path": file(t, workDir), "line": float64(1), "character": float64(1), "kind": "usage",
		})
		if !strings.Contains(result, `"definition" or "implementation"`) {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("explains that no language server is configured", func(t *testing.T) {
		_, workDir := t247LspSetup(t)
		result := t247RunTool(t, tool, map[string]any{
			"file_path": file(t, workDir), "line": float64(1), "character": float64(1), "kind": "definition",
		})
		if !strings.Contains(result, "No language server is configured") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("reports the definition location", func(t *testing.T) {
		pluginsDir, workDir := t247LspSetup(t)
		t247WriteLspPlugin(t, pluginsDir)
		result := t247RunTool(t, tool, map[string]any{
			"file_path": file(t, workDir), "line": float64(5), "character": float64(3), "kind": "definition",
		})
		if !strings.Contains(result, "1 definition(s)") || !strings.Contains(result, "def.ts:2:3") {
			t.Fatalf("result = %q", result)
		}
		if strings.Contains(result, "file:///workspace") {
			t.Fatalf("result leaked a file URI: %q", result)
		}
	})

	t.Run("resolves a relative file against the scoped workspace", func(t *testing.T) {
		pluginsDir, workDir := t247LspSetup(t)
		t247WriteLspPlugin(t, pluginsDir)
		file(t, workDir)
		t.Chdir(workDir)
		result := util.RunInWorkspaceScope(context.Background(), workDir, func(ctx context.Context) string {
			return t247RunTool(t, tool, map[string]any{
				"file_path": "sample.ts", "line": float64(5), "character": float64(3), "kind": "definition",
			})
		})
		if !strings.Contains(result, "1 definition(s)") || !strings.Contains(result, "def.ts:2:3") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("reports the implementation location", func(t *testing.T) {
		pluginsDir, workDir := t247LspSetup(t)
		t247WriteLspPlugin(t, pluginsDir)
		result := t247RunTool(t, tool, map[string]any{
			"file_path": file(t, workDir), "line": float64(5), "character": float64(3), "kind": "implementation",
		})
		if !strings.Contains(result, "1 implementation(s)") || !strings.Contains(result, "impl.ts:4:5") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("reports a missing file", func(t *testing.T) {
		pluginsDir, workDir := t247LspSetup(t)
		t247WriteLspPlugin(t, pluginsDir)
		result := t247RunTool(t, tool, map[string]any{
			"file_path": filepath.Join(workDir, "absent.ts"), "line": float64(1), "character": float64(1), "kind": "definition",
		})
		if !strings.Contains(result, "No such file") {
			t.Fatalf("result = %q", result)
		}
	})
}
