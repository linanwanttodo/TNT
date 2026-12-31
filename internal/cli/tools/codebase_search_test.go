// 文件用途：CodebaseSearch 工具测试：首次使用建索引并命中符号、无命中提示、空查询在预处理
// 与运行都拒绝、写工具写入的文件被索引拾取、纯文件改动不会自行建索引。
//
// 来源：extensions/cli/src/tools/codebaseSearch.test.ts
package tools_test

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/indexing"
	"github.com/linanwanttodo/TNT/internal/core/retrieval"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const t247CodebaseSearchConfig = `name: search-tool-test
version: 0.0.1
models:
  - name: test-chat
    provider: openai
    model: gpt-4
    roles:
      - chat
    apiKey: test
context:
  - provider: codebase
`

func t247CodebaseSearchWorkspace(t *testing.T) (string, string, string) {
	t.Helper()
	workspace := t.TempDir()
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	symbolFile := filepath.Join(workspace, "src", "math.ts")
	if err := os.MkdirAll(filepath.Dir(symbolFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(symbolFile, []byte("export function computeFibonacciSequence(n: number): number {\n  return n;\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalDir, "config.yaml"), []byte(t247CodebaseSearchConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(workspace)
	return workspace, globalDir, symbolFile
}

func t247WaitFor(check func() bool, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if check() {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func TestT247CodebaseSearchTool(t *testing.T) {
	workspace, _, symbolFile := t247CodebaseSearchWorkspace(t)
	t.Cleanup(func() { _ = indexing.SqliteDb.Close() })
	tool := tools.CodebaseSearchTool
	ctx := context.Background()

	t.Run("builds the index on first use and finds the symbol", func(t *testing.T) {
		result, err := tool.Run(map[string]any{"query": "computeFibonacciSequence"}, &tools.ToolRunContext{Signal: ctx})
		if err != nil {
			t.Fatal(err)
		}
		text := tools.ToolResultContent(result)
		if !strings.Contains(text, filepath.Base(symbolFile)) {
			t.Fatalf("result %q missing file name", text)
		}
		if !regexp.MustCompile(`:\d+:\d+`).MatchString(text) {
			t.Fatalf("result %q missing line range", text)
		}
		if !strings.Contains(text, "computeFibonacciSequence") {
			t.Fatalf("result %q missing symbol", text)
		}
	})

	t.Run("says so when nothing matches", func(t *testing.T) {
		result, err := tool.Run(map[string]any{"query": "zzz_no_such_symbol_zzz"}, &tools.ToolRunContext{Signal: ctx})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(tools.ToolResultContent(result), "No matches") {
			t.Fatalf("result = %q", tools.ToolResultContent(result))
		}
	})

	t.Run("refuses an empty query before running", func(t *testing.T) {
		if _, err := tool.Preprocess(map[string]any{"query": "  "}); err == nil || t247TntError(t, err) == nil {
			t.Fatal("preprocess should reject an empty query")
		}
		if _, err := tool.Run(map[string]any{"query": "  "}, &tools.ToolRunContext{Signal: ctx}); err == nil {
			t.Fatal("run should reject an empty query")
		} else if t247TntError(t, err) == nil {
			t.Fatal("run should return a TntError for an empty query")
		}
	})

	t.Run("picks up a file written by a tool", func(t *testing.T) {
		written := filepath.Join(workspace, "src", "written.ts")
		if _, err := tools.WriteFileTool.Run(map[string]any{
			"filepath": written,
			"content":  "export const writtenByToolMarker = 1;\n",
		}, nil); err != nil {
			t.Fatal(err)
		}
		service := retrieval.GetRetrievalService(ctx, workspace)
		found := t247WaitFor(func() bool {
			return len(service.Search(ctx, "writtenByToolMarker", 5)) > 0
		}, 8*time.Second)
		if !found {
			t.Fatal("written file was not indexed")
		}
	})

	t.Run("does not build an index for a change on its own", func(t *testing.T) {
		fresh := t.TempDir()
		changed := filepath.Join(fresh, "changed.ts")
		if err := os.WriteFile(changed, []byte("export const freshMarker = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		util.RunInWorkspaceScope(ctx, fresh, func(scoped context.Context) int {
			retrieval.ScheduleFileRefresh(scoped, changed)
			return 0
		})
		time.Sleep(500 * time.Millisecond)
		service := retrieval.GetRetrievalService(ctx, fresh)
		if service.HasIndex(ctx) {
			t.Fatal("scheduling a refresh should not build an index")
		}
	})
}
