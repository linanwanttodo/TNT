// 文件用途：MultiEdit 工具测试：预处理校验与预览、结构化失败（带编辑下标与匹配行）、
// 运行成功消息与写失败、相对路径解析。
//
// 来源：extensions/cli/src/tools/multiEdit.test.ts
package tools_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func t247MultiEditFixture(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	path := filepath.Join(dir, "test-multi-edit-file.txt")
	if err := os.WriteFile(path, []byte("Hello world\nThis is a test file\nGoodbye world"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 与实现一致地取真实路径（Windows 8.3 短路径会被 EvalSymlinks 展开成长路径）。
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	t.Cleanup(tools.ForgetSeenFiles)
	return dir, path
}

// canonicalPath 解析符号链接与 Windows 8.3 短路径，让断言与实现的真实路径一致。
func canonicalPath(t *testing.T, p string) string {
	t.Helper()
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}
	return p
}

func TestT247MultiEditPreprocess(t *testing.T) {
	const originalContent = "Hello world\nThis is a test file\nGoodbye world"
	tool := t247FindTool(t, "MultiEdit")

	t.Run("should throw error if file has not been read", func(t *testing.T) {
		_, path := t247MultiEditFixture(t)
		_, err := tool.Preprocess(map[string]any{
			"file_path": path,
			"edits":     []any{map[string]any{"old_string": "Hello world", "new_string": "Hi there"}},
		})
		if tntErr := t247TntError(t, err); tntErr.Reason != util.TntErrorReasonEditToolFileNotRead {
			t.Fatalf("reason = %q", tntErr.Reason)
		}
	})

	t.Run("should throw error if file does not exist", func(t *testing.T) {
		dir := t.TempDir()
		missing := filepath.Join(dir, "non-existent-file.txt")
		tools.MarkFileAsSeen(missing)
		_, err := tool.Preprocess(map[string]any{
			"file_path": missing,
			"edits":     []any{map[string]any{"old_string": "Hello", "new_string": "Hi"}},
		})
		if tntErr := t247TntError(t, err); tntErr.Reason != util.TntErrorReasonFileNotFound {
			t.Fatalf("reason = %q", tntErr.Reason)
		}
	})

	t.Run("should throw error if file_path is missing", func(t *testing.T) {
		_, err := tool.Preprocess(map[string]any{
			"edits": []any{map[string]any{"old_string": "Hello", "new_string": "Hi"}},
		})
		if tntErr := t247TntError(t, err); tntErr.Reason != util.TntErrorReasonFindAndReplaceMissingFilepath {
			t.Fatalf("reason = %q", tntErr.Reason)
		}
	})

	t.Run("should generate preview with diff", func(t *testing.T) {
		_, path := t247MultiEditFixture(t)
		tools.MarkFileAsSeen(path)
		result, err := tool.Preprocess(map[string]any{
			"file_path": path,
			"edits":     []any{map[string]any{"old_string": "Hello world", "new_string": "Hi there"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Preview) != 2 || result.Preview[0].Type != "text" || result.Preview[0].Content != "Will apply 1 edit to "+canonicalPath(t, path)+":" || result.Preview[1].Type != "diff" {
			t.Fatalf("preview = %#v", result.Preview)
		}
	})

	t.Run("names the failing edit index and the match lines", func(t *testing.T) {
		_, path := t247MultiEditFixture(t)
		tools.MarkFileAsSeen(path)
		_, err := tool.Preprocess(map[string]any{
			"file_path": path,
			"edits": []any{
				map[string]any{"old_string": "Hello", "new_string": "Hi"},
				map[string]any{"old_string": "world", "new_string": "universe"},
			},
		})
		tntErr := t247TntError(t, err)
		if tntErr.Reason != util.TntErrorReasonFindAndReplaceMultipleOccurrences {
			t.Fatalf("reason = %q", tntErr.Reason)
		}
		for _, want := range []string{"edit at index 1 failed", "lines 1, 3", "Next step:"} {
			if !strings.Contains(tntErr.Error(), want) {
				t.Fatalf("message %q missing %q", tntErr.Error(), want)
			}
		}
	})

	t.Run("should convert relative paths to absolute paths", func(t *testing.T) {
		const originalContent = "Hello world\nThis is a test file\nGoodbye world"
		dir := t.TempDir()
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			dir = resolved
		}
		t.Chdir(dir)
		relativePath := "test-file.txt"
		absolutePath := filepath.Join(dir, relativePath)
		if err := os.WriteFile(absolutePath, []byte(originalContent), 0o644); err != nil {
			t.Fatal(err)
		}
		tools.MarkFileAsSeen(absolutePath)
		result, err := tool.Preprocess(map[string]any{
			"file_path": relativePath,
			"edits":     []any{map[string]any{"old_string": "Hello world", "new_string": "Hi there"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Args["file_path"] != canonicalPath(t, absolutePath) {
			t.Fatalf("file_path = %#v, want %q", result.Args["file_path"], canonicalPath(t, absolutePath))
		}
		if result.Args["newContent"] != "Hi there\nThis is a test file\nGoodbye world" {
			t.Fatalf("newContent = %#v", result.Args["newContent"])
		}
	})
}

func TestT247MultiEditRun(t *testing.T) {
	const originalContent = "Hello world\nThis is a test file\nGoodbye world"
	tool := t247FindTool(t, "MultiEdit")

	t.Run("should successfully write file and return success message", func(t *testing.T) {
		_, path := t247MultiEditFixture(t)
		newContent := "Hi there\nThis is a test file\nGoodbye world"
		result, err := tool.Run(map[string]any{
			"file_path":       path,
			"newContent":      newContent,
			"originalContent": originalContent,
			"editCount":       1,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		text := tools.ToolResultContent(result)
		if !strings.HasPrefix(text, "Successfully edited "+path+" with 1 edit\nDiff:\n") {
			t.Fatalf("result = %q", text)
		}
		written, _ := os.ReadFile(path)
		if string(written) != newContent {
			t.Fatalf("written = %q", written)
		}
	})

	t.Run("should return correct message for multiple edits", func(t *testing.T) {
		_, path := t247MultiEditFixture(t)
		result, err := tool.Run(map[string]any{
			"file_path":       path,
			"newContent":      "New content",
			"originalContent": originalContent,
			"editCount":       3,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(tools.ToolResultContent(result), "Successfully edited "+path+" with 3 edits\nDiff:\n") {
			t.Fatalf("result = %q", tools.ToolResultContent(result))
		}
	})

	t.Run("should throw error if file write fails", func(t *testing.T) {
		dir, path := t247MultiEditFixture(t)
		_, err := tool.Run(map[string]any{
			"file_path":       filepath.Join(dir, filepath.Base(path)+"-missing-dir", "file.txt"),
			"newContent":      "new content",
			"originalContent": originalContent,
			"editCount":       1,
		}, nil)
		if tntErr := t247TntError(t, err); tntErr.Reason != util.TntErrorReasonFileWriteError {
			t.Fatalf("reason = %q", tntErr.Reason)
		}
	})

	t.Run("should allow editing after marking file as read", func(t *testing.T) {
		_, path := t247MultiEditFixture(t)
		tools.MarkFileAsSeen(path)
		result, err := tool.Preprocess(map[string]any{
			"file_path": path,
			"edits":     []any{map[string]any{"old_string": "Hello world", "new_string": "Hi there"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Args["newContent"] != "Hi there\nThis is a test file\nGoodbye world" {
			t.Fatalf("newContent = %#v", result.Args["newContent"])
		}
	})
}
