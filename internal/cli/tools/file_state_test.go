// 文件用途：文件读取状态测试：未读/未变/外部改写/同大小同时间戳/消失；编辑与多编辑在文件
// 移动后重放、批准期间改动重放与锚点消失拒绝；写入对未读改动拒绝、写后视为最新；变更快照。
//
// 来源：extensions/cli/src/tools/fileState.test.ts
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

func TestT247FileStateReadState(t *testing.T) {
	setup := func(t *testing.T) (string, string) {
		t.Helper()
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			dir = t.TempDir()
		}
		target := filepath.Join(dir, "subject.ts")
		tools.ForgetSeenFiles()
		t.Cleanup(tools.ForgetSeenFiles)
		return dir, target
	}

	t.Run("has nothing to compare before the file was seen", func(t *testing.T) {
		_, target := setup(t)
		if err := os.WriteFile(target, []byte("const value = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if tools.HasSeenFile(target) {
			t.Fatal("file should not be seen yet")
		}
		if tools.ChangedSinceSeen(target) {
			t.Fatal("unseen file should not report changed")
		}
	})

	t.Run("reports no change for a file left alone", func(t *testing.T) {
		_, target := setup(t)
		if err := os.WriteFile(target, []byte("const value = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		tools.MarkFileAsSeen(target)
		if tools.ChangedSinceSeen(target) {
			t.Fatal("unchanged file reported changed")
		}
	})

	t.Run("reports the change a rewrite outside TNT made", func(t *testing.T) {
		_, target := setup(t)
		if err := os.WriteFile(target, []byte("const value = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		tools.MarkFileAsSeen(target)
		if err := os.WriteFile(target, []byte("const value = 222;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if !tools.ChangedSinceSeen(target) {
			t.Fatal("external rewrite not detected")
		}
	})

	t.Run("detects a rewrite that kept the size and timestamp", func(t *testing.T) {
		_, target := setup(t)
		if err := os.WriteFile(target, []byte("alpha"), 0o644); err != nil {
			t.Fatal(err)
		}
		tools.MarkFileAsSeen(target)
		before, err := os.Stat(target)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte("bravo"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(target, before.ModTime(), before.ModTime()); err != nil {
			t.Fatal(err)
		}
		if !tools.ChangedSinceSeen(target) {
			t.Fatal("same-size, same-mtime rewrite not detected")
		}
	})

	t.Run("treats a file that disappeared as not what was seen", func(t *testing.T) {
		_, target := setup(t)
		if err := os.WriteFile(target, []byte("const value = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		tools.MarkFileAsSeen(target)
		if err := os.Remove(target); err != nil {
			t.Fatal(err)
		}
		if !tools.ChangedSinceSeen(target) {
			t.Fatal("deleted file should read as changed")
		}
	})
}

func t247FileStateReadWithTool(t *testing.T, target string) string {
	t.Helper()
	read := t247FindTool(t, "Read")
	result, err := read.Run(map[string]any{"filepath": target}, &tools.ToolRunContext{ParallelToolCallCount: 1})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return tools.ToolResultContent(result)
}

func TestT247FileStateEditMoved(t *testing.T) {
	setup := func(t *testing.T) string {
		t.Helper()
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			dir = t.TempDir()
		}
		target := filepath.Join(dir, "subject.ts")
		tools.ForgetSeenFiles()
		t.Cleanup(tools.ForgetSeenFiles)
		return target
	}
	edit := tools.EditTool

	t.Run("replays an edit against the file's current contents", func(t *testing.T) {
		target := setup(t)
		if err := os.WriteFile(target, []byte("const value = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t247FileStateReadWithTool(t, target)
		if err := os.WriteFile(target, []byte("const injected = 2;\nconst value = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		planned, err := edit.Preprocess(map[string]any{
			"file_path": target, "old_string": "const value = 1;", "new_string": "const value = 3;",
		})
		if err != nil {
			t.Fatal(err)
		}
		result, err := edit.Run(planned.Args, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(tools.ToolResultContent(result), "Successfully edited") {
			t.Fatalf("result = %q", tools.ToolResultContent(result))
		}
		written, _ := os.ReadFile(target)
		if string(written) != "const injected = 2;\nconst value = 3;\n" {
			t.Fatalf("written = %q", written)
		}
	})

	t.Run("accepts the edit once the model has read the change", func(t *testing.T) {
		target := setup(t)
		if err := os.WriteFile(target, []byte("const value = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t247FileStateReadWithTool(t, target)
		if err := os.WriteFile(target, []byte("const value = 222;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t247FileStateReadWithTool(t, target)
		planned, err := edit.Preprocess(map[string]any{
			"file_path": target, "old_string": "const value = 222;", "new_string": "const value = 3;",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := edit.Run(planned.Args, nil); err != nil {
			t.Fatal(err)
		}
		written, _ := os.ReadFile(target)
		if !strings.Contains(string(written), "const value = 3;") {
			t.Fatalf("written = %q", written)
		}
	})

	t.Run("replays an approved edit when the file changed during approval", func(t *testing.T) {
		target := setup(t)
		if err := os.WriteFile(target, []byte("const value = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t247FileStateReadWithTool(t, target)
		planned, err := edit.Preprocess(map[string]any{
			"file_path": target, "old_string": "const value = 1;", "new_string": "const value = 3;",
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte("const injected = 2;\nconst value = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		result, err := edit.Run(planned.Args, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(tools.ToolResultContent(result), "Reapplied the approved edit") {
			t.Fatalf("result = %q", tools.ToolResultContent(result))
		}
		written, _ := os.ReadFile(target)
		if string(written) != "const injected = 2;\nconst value = 3;\n" {
			t.Fatalf("written = %q", written)
		}
	})

	t.Run("returns current context when a stale edit's anchor disappeared", func(t *testing.T) {
		target := setup(t)
		if err := os.WriteFile(target, []byte("const value = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t247FileStateReadWithTool(t, target)
		planned, err := edit.Preprocess(map[string]any{
			"file_path": target, "old_string": "const value = 1;", "new_string": "const value = 3;",
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte("const value = 222;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err = edit.Run(planned.Args, nil)
		var tntErr *util.TntError
		if !errors.As(err, &tntErr) || tntErr.Reason != util.TntErrorReasonFindAndReplaceOldStringNotFound {
			t.Fatalf("err = %v", err)
		}
		if !strings.Contains(err.Error(), "const value = 222") {
			t.Fatalf("message = %q", err.Error())
		}
		written, _ := os.ReadFile(target)
		if string(written) != "const value = 222;\n" {
			t.Fatalf("written = %q", written)
		}
	})

	t.Run("does not mistake its own edit for somebody else's", func(t *testing.T) {
		target := setup(t)
		if err := os.WriteFile(target, []byte("const value = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t247FileStateReadWithTool(t, target)
		first, err := edit.Preprocess(map[string]any{
			"file_path": target, "old_string": "const value = 1;", "new_string": "const value = 22;",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := edit.Run(first.Args, nil); err != nil {
			t.Fatal(err)
		}
		second, err := edit.Preprocess(map[string]any{
			"file_path": target, "old_string": "const value = 22;", "new_string": "const value = 33;",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := edit.Run(second.Args, nil); err != nil {
			t.Fatal(err)
		}
		written, _ := os.ReadFile(target)
		if !strings.Contains(string(written), "const value = 33;") {
			t.Fatalf("written = %q", written)
		}
	})
}

func TestT247FileStateMultiEditMoved(t *testing.T) {
	setup := func(t *testing.T) string {
		t.Helper()
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			dir = t.TempDir()
		}
		target := filepath.Join(dir, "subject.ts")
		tools.ForgetSeenFiles()
		t.Cleanup(tools.ForgetSeenFiles)
		return target
	}
	tool := t247FindTool(t, "MultiEdit")

	t.Run("applies none of the edits when one of them cannot be found", func(t *testing.T) {
		target := setup(t)
		original := "const value = 1;\nexport const flag = 2;\n"
		if err := os.WriteFile(target, []byte(original), 0o644); err != nil {
			t.Fatal(err)
		}
		t247FileStateReadWithTool(t, target)
		_, err := tool.Preprocess(map[string]any{
			"file_path": target,
			"edits": []any{
				map[string]any{"old_string": "const value = 1;", "new_string": "const value = 9;"},
				map[string]any{"old_string": "export const missing = 7;", "new_string": "x = 1;"},
			},
		})
		if err == nil {
			t.Fatal("expected an error")
		}
		written, _ := os.ReadFile(target)
		if string(written) != original {
			t.Fatalf("file should be untouched: %q", written)
		}
	})

	t.Run("replays an approved multi-edit when the file changed during approval", func(t *testing.T) {
		target := setup(t)
		if err := os.WriteFile(target, []byte("const value = 1;\nexport const flag = 2;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t247FileStateReadWithTool(t, target)
		planned, err := tool.Preprocess(map[string]any{
			"file_path": target,
			"edits":     []any{map[string]any{"old_string": "const value = 1;", "new_string": "const value = 3;"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte("const value = 1;\nexport const flag = 222;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		result, err := tool.Run(planned.Args, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(tools.ToolResultContent(result), "Reapplied the approved edit") {
			t.Fatalf("result = %q", tools.ToolResultContent(result))
		}
		written, _ := os.ReadFile(target)
		if string(written) != "const value = 3;\nexport const flag = 222;\n" {
			t.Fatalf("written = %q", written)
		}
	})

	t.Run("does not mistake its own edit for somebody else's", func(t *testing.T) {
		target := setup(t)
		if err := os.WriteFile(target, []byte("const value = 1;\nexport const flag = 2;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t247FileStateReadWithTool(t, target)
		first, err := tool.Preprocess(map[string]any{
			"file_path": target,
			"edits":     []any{map[string]any{"old_string": "const value = 1;", "new_string": "const value = 22;"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tool.Run(first.Args, nil); err != nil {
			t.Fatal(err)
		}
		second, err := tool.Preprocess(map[string]any{
			"file_path": target,
			"edits":     []any{map[string]any{"old_string": "export const flag = 2;", "new_string": "export const flag = 33;"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tool.Run(second.Args, nil); err != nil {
			t.Fatal(err)
		}
		written, _ := os.ReadFile(target)
		if !strings.Contains(string(written), "const value = 22;") || !strings.Contains(string(written), "flag = 33;") {
			t.Fatalf("written = %q", written)
		}
	})
}

func TestT247FileStateWriteMoved(t *testing.T) {
	setup := func(t *testing.T) string {
		t.Helper()
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			dir = t.TempDir()
		}
		target := filepath.Join(dir, "subject.ts")
		tools.ForgetSeenFiles()
		t.Cleanup(tools.ForgetSeenFiles)
		return target
	}
	write := tools.WriteFileTool

	t.Run("refuses to overwrite a file the model read too many edits ago", func(t *testing.T) {
		target := setup(t)
		if err := os.WriteFile(target, []byte("const value = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t247FileStateReadWithTool(t, target)
		if err := os.WriteFile(target, []byte("const value = 222;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := write.Run(map[string]any{"filepath": target, "content": "export const dropped = 1;\n"}, nil)
		if !errors.As(err, new(*util.TntError)) {
			t.Fatalf("expected a TntError, got %v", err)
		}
		if !strings.Contains(err.Error(), "current content") || !strings.Contains(err.Error(), "const value = 222") {
			t.Fatalf("message = %q", err.Error())
		}
		written, _ := os.ReadFile(target)
		if string(written) != "const value = 222;\n" {
			t.Fatalf("written = %q", written)
		}
	})

	t.Run("still writes a file nobody read through TNT", func(t *testing.T) {
		target := setup(t)
		if err := os.WriteFile(target, []byte("const value = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := write.Run(map[string]any{"filepath": target, "content": "export const created = 1;\n"}, nil); err != nil {
			t.Fatal(err)
		}
		written, _ := os.ReadFile(target)
		if !strings.Contains(string(written), "export const created") {
			t.Fatalf("written = %q", written)
		}
	})

	t.Run("counts its own write as the newest thing the model saw", func(t *testing.T) {
		target := setup(t)
		if err := os.WriteFile(target, []byte("const value = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t247FileStateReadWithTool(t, target)
		if _, err := write.Run(map[string]any{"filepath": target, "content": "export const rewritten = 1;\n"}, nil); err != nil {
			t.Fatal(err)
		}
		if tools.ChangedSinceSeen(target) {
			t.Fatal("own write should not read as externally changed")
		}
	})
}

func TestT247FileStateChangedSnapshots(t *testing.T) {
	t.Run("keeps the content the model was shown", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "a.ts")
		if err := os.WriteFile(target, []byte("old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		tools.ForgetSeenFiles()
		t.Cleanup(tools.ForgetSeenFiles)
		tools.MarkFileAsSeen(target)
		if err := os.WriteFile(target, []byte("new\n\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		changed := tools.ChangedFilesSinceSeen()
		if len(changed) != 1 {
			t.Fatalf("changed = %#v", changed)
		}
		expectedPath, err := filepath.EvalSymlinks(target)
		if err != nil {
			expectedPath = target
		}
		if changed[0].Path != expectedPath || changed[0].Deleted {
			t.Fatalf("changed[0] = %#v", changed[0])
		}
		if changed[0].Previous == nil || *changed[0].Previous != "old\n" {
			t.Fatalf("previous = %#v", changed[0].Previous)
		}
	})
}
