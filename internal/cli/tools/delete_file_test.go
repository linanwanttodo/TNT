// 文件用途：Delete 工具测试：可删除路径校验、文件/目录移入回收站、符号链接不删目标、
// 删除前预览。
//
// 来源：extensions/cli/src/tools/deleteFile.test.ts
package tools_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func t247TrashEntries(t *testing.T, trashHome string) []string {
	t.Helper()
	root := filepath.Join(trashHome, "trash")
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestT247AssertDeletablePath(t *testing.T) {
	workspace := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(workspace); err == nil {
		workspace = resolved
	}
	if err := os.MkdirAll(filepath.Join(workspace, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, ".git", "config"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := tools.AssertDeletablePath(workspace, workspace); err == nil || !strings.Contains(err.Error(), "workspace root") {
		t.Fatalf("root: %v", err)
	}
	if _, err := tools.AssertDeletablePath(filepath.Join(workspace, ".git", "config"), workspace); err == nil || !strings.Contains(err.Error(), ".git") {
		t.Fatalf(".git: %v", err)
	}
	if _, err := tools.AssertDeletablePath(filepath.Join(workspace, "..", "escape.txt"), workspace); err == nil || !strings.Contains(err.Error(), "inside the workspace") {
		t.Fatalf("escape: %v", err)
	}
	if _, err := tools.AssertDeletablePath(filepath.Join(workspace, "missing.txt"), workspace); err == nil || !strings.Contains(err.Error(), "No such file") {
		t.Fatalf("missing: %v", err)
	}
}

func TestT247Delete(t *testing.T) {
	tool := t247FindTool(t, "Delete")

	setup := func(t *testing.T) (string, string) {
		t.Helper()
		workspace, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			workspace = t.TempDir()
		}
		trashHome := t.TempDir()
		t.Chdir(workspace)
		t.Setenv("TNT_GLOBAL_DIR", trashHome)
		return workspace, trashHome
	}

	t.Run("moves a file into the trash and says where it went", func(t *testing.T) {
		workspace, trashHome := setup(t)
		file := filepath.Join(workspace, "notes.txt")
		if err := os.WriteFile(file, []byte("keep this\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		result, err := tool.Run(map[string]any{"filepath": file}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("file still exists: %v", err)
		}
		if !strings.Contains(tools.ToolResultContent(result), "recoverable") {
			t.Fatalf("result = %q", tools.ToolResultContent(result))
		}
		entries := t247TrashEntries(t, trashHome)
		if len(entries) == 0 {
			t.Fatal("no trash entry created")
		}
		relative, _ := filepath.Rel(permissions.WorkspaceRoot(), file)
		restored := filepath.Join(trashHome, "trash", entries[0], relative)
		content, err := os.ReadFile(restored)
		if err != nil {
			t.Fatalf("reading restored file: %v", err)
		}
		if string(content) != "keep this\n" {
			t.Fatalf("restored content = %q", content)
		}
	})

	t.Run("requires recursive for a directory, then moves the whole tree", func(t *testing.T) {
		workspace, trashHome := setup(t)
		directory := filepath.Join(workspace, "dir")
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, "a.txt"), []byte("a\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		if _, err := tool.Run(map[string]any{"filepath": directory}, nil); err == nil || !strings.Contains(err.Error(), "recursive: true") {
			t.Fatalf("err = %v", err)
		}
		if _, err := tool.Run(map[string]any{"filepath": directory, "recursive": true}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(directory); !os.IsNotExist(err) {
			t.Fatalf("directory still exists: %v", err)
		}
		entries := t247TrashEntries(t, trashHome)
		if len(entries) == 0 {
			t.Fatal("no trash entry created")
		}
		relative, _ := filepath.Rel(permissions.WorkspaceRoot(), directory)
		restored := filepath.Join(trashHome, "trash", entries[0], relative, "a.txt")
		content, err := os.ReadFile(restored)
		if err != nil {
			t.Fatalf("reading restored file: %v", err)
		}
		if string(content) != "a\n" {
			t.Fatalf("restored content = %q", content)
		}
	})

	t.Run("deletes a symlink without deleting its target", func(t *testing.T) {
		workspace, _ := setup(t)
		outside := t.TempDir()
		link := filepath.Join(workspace, "link")
		if err := os.Symlink(outside, link); err != nil {
			t.Skipf("symlink creation is unavailable: %v", err)
		}
		if _, err := tool.Run(map[string]any{"filepath": link}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(link); !os.IsNotExist(err) {
			t.Fatalf("symlink still exists: %v", err)
		}
		if _, err := os.Stat(outside); err != nil {
			t.Fatalf("symlink target was deleted: %v", err)
		}
	})

	t.Run("previews the deletion before it runs", func(t *testing.T) {
		workspace, _ := setup(t)
		path := filepath.Join(workspace, "notes.txt")
		processed := t247Preprocess(t, tool, map[string]any{"filepath": path})
		encoded, err := json.Marshal(processed.Preview)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(encoded), "Will delete") {
			t.Fatalf("preview = %s", encoded)
		}
	})
}
