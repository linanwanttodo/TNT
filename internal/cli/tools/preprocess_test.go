// 文件用途：各工具预处理预览测试：Fetch/List/Read/Bash/Search/Diff/Write 的将被调用说明。
//
// 来源：extensions/cli/src/tools/preprocess.test.ts
package tools_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func t247Preprocess(t *testing.T, tool *tools.Tool, args map[string]any) tools.PreprocessToolCallResult {
	t.Helper()
	if tool.Preprocess == nil {
		t.Fatalf("tool %s has no preprocess", tool.Name)
	}
	result, err := tool.Preprocess(args)
	if err != nil {
		t.Fatalf("unexpected preprocess error: %v", err)
	}
	return result
}

func TestT247ToolPreprocess(t *testing.T) {
	t.Run("fetchTool.preprocess", func(t *testing.T) {
		for _, args := range []map[string]any{
			{"url": "https://example.com"},
			{"url": "https://example.com", "timeout": float64(5000)},
		} {
			result := t247Preprocess(t, tools.FetchTool, args)
			if len(result.Preview) != 1 || result.Preview[0].Type != "text" || result.Preview[0].Content != "Will fetch: https://example.com" {
				t.Fatalf("preview = %#v", result.Preview)
			}
			if result.Args["url"] != "https://example.com" {
				t.Fatalf("args = %#v", result.Args)
			}
		}
	})

	t.Run("listFilesTool.preprocess", func(t *testing.T) {
		list := t247FindTool(t, "List")

		dir := t.TempDir()
		result := t247Preprocess(t, list, map[string]any{"dirpath": dir})
		if result.Args["dirpath"] != dir {
			t.Fatalf("dirpath = %#v, want %q", result.Args["dirpath"], dir)
		}
		want := "Will list files in: " + tools.FormatToolArgument(dir)
		if len(result.Preview) != 1 || result.Preview[0].Content != want {
			t.Fatalf("preview = %#v, want %q", result.Preview, want)
		}

		empty := t247Preprocess(t, list, map[string]any{})
		cwd, _ := os.Getwd()
		if empty.Args["dirpath"] != cwd {
			t.Fatalf("dirpath = %#v, want %q", empty.Args["dirpath"], cwd)
		}

		// Windows 上 "/no/such/directory" 是当前盘根路径、会被规范成 D:/no/such/directory，
		// 这里改用临时目录下确定不存在的路径来断言缺失错误。
		missing := "/no/such/directory"
		if runtime.GOOS == "windows" {
			missing = filepath.Join(t.TempDir(), "no-such-directory")
		}
		_, err := list.Preprocess(map[string]any{"dirpath": missing})
		if err == nil {
			t.Fatal("expected an error for a missing directory")
		}
		wantMissing := "Directory does not exist: " + util.ToDisplayPath(filepath.Clean(missing))
		if !strings.Contains(err.Error(), wantMissing) {
			t.Fatalf("error = %q, want it to contain %q", err.Error(), wantMissing)
		}
	})

	t.Run("readFileTool.preprocess", func(t *testing.T) {
		read := t247FindTool(t, "Read")
		args := map[string]any{"filepath": "path/to/file.txt"}
		result := t247Preprocess(t, read, args)
		if result.Args["filepath"] != "path/to/file.txt" {
			t.Fatalf("args = %#v", result.Args)
		}
		if len(result.Preview) != 1 || result.Preview[0].Content != "Will read path/to/file.txt" {
			t.Fatalf("preview = %#v", result.Preview)
		}
	})

	t.Run("runTerminalCommandTool.preprocess", func(t *testing.T) {
		bash := t247FindTool(t, "Bash")
		short := t247Preprocess(t, bash, map[string]any{"command": "ls -la"})
		if len(short.Preview) != 1 || short.Preview[0].Content != "Will run: ls -la" {
			t.Fatalf("preview = %#v", short.Preview)
		}

		longCommand := strings.Repeat("a", 100)
		truncated := t247Preprocess(t, bash, map[string]any{"command": longCommand})
		want := "Will run: " + strings.Repeat("a", 60) + "..."
		if len(truncated.Preview) != 1 || truncated.Preview[0].Content != want {
			t.Fatalf("preview = %#v, want %q", truncated.Preview, want)
		}
	})

	t.Run("searchCodeTool.preprocess", func(t *testing.T) {
		search := t247FindTool(t, "Search")
		short := t247Preprocess(t, search, map[string]any{"pattern": "searchTerm"})
		if len(short.Preview) != 1 || short.Preview[0].Content != `Will search for: "searchTerm"` {
			t.Fatalf("preview = %#v", short.Preview)
		}

		longPattern := strings.Repeat("a", 100)
		truncated := t247Preprocess(t, search, map[string]any{"pattern": longPattern})
		want := `Will search for: "` + strings.Repeat("a", 50) + `..."`
		if len(truncated.Preview) != 1 || truncated.Preview[0].Content != want {
			t.Fatalf("preview = %#v, want %q", truncated.Preview, want)
		}
	})

	t.Run("viewDiffTool.preprocess", func(t *testing.T) {
		if t247FindTool(t, "Diff").Preprocess == nil {
			t.Fatal("Diff has no preprocess")
		}
		for _, args := range []map[string]any{{"path": "/repo/path"}, {}} {
			result := t247Preprocess(t, tools.ViewDiffTool, args)
			if len(result.Preview) != 1 || result.Preview[0].Content != "Will show git diff" {
				t.Fatalf("preview = %#v", result.Preview)
			}
		}
	})

	t.Run("writeFileTool.preprocess", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)

		existing := filepath.Join(dir, "existing.txt")
		if err := os.WriteFile(existing, []byte("old content"), 0o644); err != nil {
			t.Fatal(err)
		}
		args := map[string]any{"filepath": existing, "content": "new content"}
		withDiff := t247Preprocess(t, tools.WriteFileTool, args)
		if len(withDiff.Preview) != 2 || withDiff.Preview[0].Content != "Preview of changes:" || withDiff.Preview[1].Type != "diff" {
			t.Fatalf("preview = %#v", withDiff.Preview)
		}

		newArgs := map[string]any{"filepath": "path/to/file.txt", "content": "line 1\nline 2\nline 3\nline 4"}
		newPreview := t247Preprocess(t, tools.WriteFileTool, newArgs)
		if len(newPreview.Preview) != 5 {
			t.Fatalf("preview = %#v", newPreview.Preview)
		}
		if newPreview.Preview[0].Content != "New file content:" {
			t.Fatalf("first preview = %#v", newPreview.Preview[0])
		}
		for i := 1; i <= 3; i++ {
			if newPreview.Preview[i].Content != "line "+itoa247(i) {
				t.Fatalf("preview[%d] = %#v", i, newPreview.Preview[i])
			}
			if newPreview.Preview[i].PaddingLeft == nil || *newPreview.Preview[i].PaddingLeft != 2 {
				t.Fatalf("preview[%d] padding = %#v", i, newPreview.Preview[i].PaddingLeft)
			}
		}
		if newPreview.Preview[4].Content != "... (1 more lines)" {
			t.Fatalf("last preview = %#v", newPreview.Preview[4])
		}

		emptyLineArgs := map[string]any{"filepath": "path/to/file2.txt", "content": "line 1\n\nline 3"}
		emptyPreview := t247Preprocess(t, tools.WriteFileTool, emptyLineArgs)
		serialized, _ := json.Marshal(emptyPreview.Preview)
		if !strings.Contains(string(serialized), `{"type":"text","content":" ","paddingLeft":2}`) &&
			!strings.Contains(string(serialized), `{"type":"text","content":" ","color":"","paddingLeft":2}`) {
			t.Fatalf("preview = %s", serialized)
		}

		// 读取路径失败时按新文件处理，仍返回可读预览而不是抛出。
		brokenArgs := map[string]any{"filepath": "bad\x00path", "content": "new content"}
		broken := t247Preprocess(t, tools.WriteFileTool, brokenArgs)
		if len(broken.Preview) != 2 || broken.Preview[0].Content != "New file content:" || broken.Preview[1].Content != "new content" {
			t.Fatalf("preview = %#v", broken.Preview)
		}
		if broken.Preview[1].PaddingLeft == nil || *broken.Preview[1].PaddingLeft != 2 {
			t.Fatalf("padding = %#v", broken.Preview[1].PaddingLeft)
		}
	})
}
