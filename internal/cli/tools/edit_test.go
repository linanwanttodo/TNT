// 文件用途：Edit 工具测试：预处理校验（未读/缺文件/未找到/重复/相同/替换预览/配方保留）与
// 运行（写文件、写失败、批准期间被外部修改的重放与锚点消失拒绝）、读取后编辑。
//
// 来源：extensions/cli/src/tools/edit.test.ts
package tools_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func t247TntError(t *testing.T, err error) *util.TntError {
	t.Helper()
	var tntErr *util.TntError
	if !errors.As(err, &tntErr) {
		t.Fatalf("expected a TntError, got %v", err)
	}
	return tntErr
}

func t247EditFixture(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	path := filepath.Join(dir, "test-edit-file.txt")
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

func TestT247EditPreprocess(t *testing.T) {
	const originalContent = "Hello world\nThis is a test file\nGoodbye world"
	tool := tools.EditTool

	t.Run("should throw error if file has not been read", func(t *testing.T) {
		_, path := t247EditFixture(t)
		_, err := tool.Preprocess(map[string]any{
			"file_path": path, "old_string": "Hello world", "new_string": "Hi there",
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
			"file_path": missing, "old_string": "Hello", "new_string": "Hi",
		})
		if tntErr := t247TntError(t, err); tntErr.Reason != util.TntErrorReasonFileNotFound {
			t.Fatalf("reason = %q", tntErr.Reason)
		}
	})

	t.Run("should throw error if old_string is not found", func(t *testing.T) {
		_, path := t247EditFixture(t)
		tools.MarkFileAsSeen(path)
		_, err := tool.Preprocess(map[string]any{
			"file_path": path, "old_string": "Not found", "new_string": "Hi there",
		})
		tntErr := t247TntError(t, err)
		if tntErr.Reason != util.TntErrorReasonFindAndReplaceOldStringNotFound {
			t.Fatalf("reason = %q", tntErr.Reason)
		}
		if !strings.Contains(tntErr.Error(), `Searched for the line "Not found"`) || !strings.Contains(tntErr.Error(), "Read the file again") {
			t.Fatalf("message = %q", tntErr.Error())
		}
	})

	t.Run("should throw error if old_string appears multiple times and replace_all is false", func(t *testing.T) {
		_, path := t247EditFixture(t)
		tools.MarkFileAsSeen(path)
		_, err := tool.Preprocess(map[string]any{
			"file_path": path, "old_string": "world", "new_string": "universe", "replace_all": false,
		})
		if tntErr := t247TntError(t, err); tntErr.Reason != util.TntErrorReasonFindAndReplaceMultipleOccurrences {
			t.Fatalf("reason = %q", tntErr.Reason)
		}
	})

	t.Run("names the lines of every match when old_string is not unique", func(t *testing.T) {
		_, path := t247EditFixture(t)
		tools.MarkFileAsSeen(path)
		_, err := tool.Preprocess(map[string]any{
			"file_path": path, "old_string": "world", "new_string": "universe", "replace_all": false,
		})
		if err == nil {
			t.Fatal("expected an error")
		}
		for _, want := range []string{"Error: old_string is not unique", "lines 1, 3", "Next step:", "replace_all=true"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("message %q missing %q", err.Error(), want)
			}
		}
	})

	t.Run("structures a miss as what, why and next step, keeping the context", func(t *testing.T) {
		_, path := t247EditFixture(t)
		tools.MarkFileAsSeen(path)
		_, err := tool.Preprocess(map[string]any{
			"file_path": path, "old_string": "Not found", "new_string": "Hi there",
		})
		if err == nil {
			t.Fatal("expected an error")
		}
		message := err.Error()
		for _, want := range []string{"Error: old_string was not found", `Why: Searched for the line "Not found"`, "Next step: read"} {
			if !strings.Contains(message, want) {
				t.Fatalf("message %q missing %q", message, want)
			}
		}
	})

	t.Run("should throw error if old_string and new_string are the same", func(t *testing.T) {
		_, path := t247EditFixture(t)
		tools.MarkFileAsSeen(path)
		_, err := tool.Preprocess(map[string]any{
			"file_path": path, "old_string": "Hello world", "new_string": "Hello world",
		})
		if tntErr := t247TntError(t, err); tntErr.Reason != util.TntErrorReasonFindAndReplaceIdenticalOldAndNewStrings {
			t.Fatalf("reason = %q", tntErr.Reason)
		}
	})

	t.Run("should successfully preprocess valid single replacement", func(t *testing.T) {
		_, path := t247EditFixture(t)
		tools.MarkFileAsSeen(path)
		result, err := tool.Preprocess(map[string]any{
			"file_path": path, "old_string": "Hello world", "new_string": "Hi there",
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Args["resolvedPath"] != path || result.Args["oldContent"] != originalContent {
			t.Fatalf("args = %#v", result.Args)
		}
		if result.Args["newContent"] != "Hi there\nThis is a test file\nGoodbye world" || result.Args["oldString"] != "Hello world" || result.Args["newString"] != "Hi there" || result.Args["replaceAll"] != false {
			t.Fatalf("args = %#v", result.Args)
		}
		if len(result.Preview) != 2 || result.Preview[0].Type != "text" || result.Preview[0].Content != "Will make the following changes:" || result.Preview[1].Type != "diff" {
			t.Fatalf("preview = %#v", result.Preview)
		}
	})

	t.Run("should successfully preprocess replace_all", func(t *testing.T) {
		_, path := t247EditFixture(t)
		tools.MarkFileAsSeen(path)
		result, err := tool.Preprocess(map[string]any{
			"file_path": path, "old_string": "world", "new_string": "universe", "replace_all": true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Args["newContent"] != "Hello universe\nThis is a test file\nGoodbye universe" {
			t.Fatalf("newContent = %q", result.Args["newContent"])
		}
	})

	t.Run("keeps the replacement recipe for a safe rebase after approval", func(t *testing.T) {
		_, path := t247EditFixture(t)
		tools.MarkFileAsSeen(path)
		result, err := tool.Preprocess(map[string]any{
			"file_path": path, "old_string": "Hello world", "new_string": "Hi there",
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Args["oldString"] != "Hello world" || result.Args["newString"] != "Hi there" || result.Args["replaceAll"] != false {
			t.Fatalf("args = %#v", result.Args)
		}
	})
}

func TestT247EditRun(t *testing.T) {
	const originalContent = "Hello world\nThis is a test file\nGoodbye world"
	tool := tools.EditTool

	t.Run("should successfully write file and return success message", func(t *testing.T) {
		_, path := t247EditFixture(t)
		newContent := "Hi there\nThis is a test file\nGoodbye world"
		result, err := tool.Run(map[string]any{
			"resolvedPath": path, "newContent": newContent, "oldContent": originalContent,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		text := tools.ToolResultContent(result)
		if !strings.HasPrefix(text, "Successfully edited "+path+"\nDiff:\n") {
			t.Fatalf("result = %q", text)
		}
		written, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(written) != newContent {
			t.Fatalf("written = %q", written)
		}
	})

	t.Run("should throw error if file write fails", func(t *testing.T) {
		dir, path := t247EditFixture(t)
		_, err := tool.Run(map[string]any{
			"resolvedPath": filepath.Join(dir, filepath.Base(path)+"-missing-dir", "file.txt"),
			"newContent":   "new content",
			"oldContent":   originalContent,
		}, nil)
		if tntErr := t247TntError(t, err); tntErr.Reason != util.TntErrorReasonFileWriteError {
			t.Fatalf("reason = %q", tntErr.Reason)
		}
	})

	t.Run("replays the replacement on a file changed during approval", func(t *testing.T) {
		_, path := t247EditFixture(t)
		changed := "Header added externally\nHello world\nGoodbye world"
		if err := os.WriteFile(path, []byte(changed), 0o644); err != nil {
			t.Fatal(err)
		}
		result, err := tool.Run(map[string]any{
			"resolvedPath": path,
			"newContent":   "Hi there\nThis is a test file\nGoodbye world",
			"oldContent":   originalContent,
			"oldString":    "Hello world",
			"newString":    "Hi there",
			"replaceAll":   false,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(tools.ToolResultContent(result), "Successfully edited "+path) {
			t.Fatalf("result = %q", tools.ToolResultContent(result))
		}
		written, _ := os.ReadFile(path)
		if string(written) != "Header added externally\nHi there\nGoodbye world" {
			t.Fatalf("written = %q", written)
		}
	})

	t.Run("refuses a stale replacement whose anchor no longer exists", func(t *testing.T) {
		_, path := t247EditFixture(t)
		changed := "Header added externally\nGoodbye world"
		if err := os.WriteFile(path, []byte(changed), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := tool.Run(map[string]any{
			"resolvedPath": path,
			"newContent":   "Hi there\nThis is a test file\nGoodbye world",
			"oldContent":   originalContent,
			"oldString":    "Hello world",
			"newString":    "Hi there",
			"replaceAll":   false,
		}, nil)
		if tntErr := t247TntError(t, err); tntErr.Reason != util.TntErrorReasonFindAndReplaceOldStringNotFound {
			t.Fatalf("reason = %q", tntErr.Reason)
		}
		written, _ := os.ReadFile(path)
		if string(written) != changed {
			t.Fatalf("file should be unchanged: %q", written)
		}
	})

	t.Run("should allow editing after marking file as read", func(t *testing.T) {
		_, path := t247EditFixture(t)
		tools.MarkFileAsSeen(path)
		result, err := tool.Preprocess(map[string]any{
			"file_path": path, "old_string": "Hello world", "new_string": "Hi there",
		})
		if err != nil {
			t.Fatal(err)
		}
		newContent, _ := result.Args["newContent"].(string)
		if !strings.Contains(newContent, "Hi there") {
			t.Fatalf("newContent = %q", newContent)
		}
	})
}
