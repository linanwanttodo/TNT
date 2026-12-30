// 已保存 workflow 管理测试（对应 core/workflow/saved.vitest.ts）。
//
// 来源：core/workflow/saved.vitest.ts
package workflow

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newSavedTestDirs(t *testing.T) (string, SavedWorkflowDirs) {
	t.Helper()
	root := t.TempDir()
	dirs := SavedWorkflowDirs{
		ProjectDir:    filepath.Join(root, "project"),
		GlobalDirPath: filepath.Join(root, "global"),
	}
	return root, dirs
}

func savedErrCode(err error) SavedWorkflowErrorCode {
	var savedErr *SavedWorkflowError
	if errors.As(err, &savedErr) {
		return savedErr.Code
	}
	return ""
}

func TestSavedWorkflowManagement(t *testing.T) {
	t.Run("lists both scopes unshadowed for management", func(t *testing.T) {
		_, dirs := newSavedTestDirs(t)
		if _, err := SaveWorkflow("audit", "return 1;", SavedScopeProject, dirs, SaveWorkflowOptions{}); err != nil {
			t.Fatal(err)
		}
		if _, err := SaveWorkflow("audit", "return 2;", SavedScopeGlobal, dirs, SaveWorkflowOptions{}); err != nil {
			t.Fatal(err)
		}
		all := ListAllSavedWorkflows(dirs)
		got := []string{}
		for _, w := range all {
			got = append(got, w.Name+":"+string(w.Scope))
		}
		if strings.Join(got, ",") != "audit:global,audit:project" {
			t.Fatalf("got %v", got)
		}
		read, err := ReadSavedWorkflowInScope("audit", SavedScopeGlobal, dirs)
		if err != nil || read.Script != "return 2;" {
			t.Fatalf("read=%v err=%v", read, err)
		}
	})

	t.Run("deletes only the named scope and reports a missing file", func(t *testing.T) {
		_, dirs := newSavedTestDirs(t)
		if _, err := SaveWorkflow("audit", "return 1;", SavedScopeProject, dirs, SaveWorkflowOptions{}); err != nil {
			t.Fatal(err)
		}
		if _, err := SaveWorkflow("audit", "return 2;", SavedScopeGlobal, dirs, SaveWorkflowOptions{}); err != nil {
			t.Fatal(err)
		}
		if err := DeleteSavedWorkflow("audit", SavedScopeProject, dirs); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dirs.ProjectDir, "audit.ts")); !os.IsNotExist(err) {
			t.Fatalf("project file should be gone, err=%v", err)
		}
		if _, err := os.Stat(filepath.Join(dirs.GlobalDirPath, "audit.ts")); err != nil {
			t.Fatalf("global file should exist: %v", err)
		}
		err := DeleteSavedWorkflow("audit", SavedScopeProject, dirs)
		if err == nil {
			t.Fatal("expected error for missing delete")
		}
		if code := savedErrCode(err); code != SavedErrNotFound {
			t.Fatalf("code = %q, want notFound", code)
		}
	})

	t.Run("promotes project to global and moves back", func(t *testing.T) {
		_, dirs := newSavedTestDirs(t)
		if _, err := SaveWorkflow("audit", "return 1;", SavedScopeProject, dirs, SaveWorkflowOptions{}); err != nil {
			t.Fatal(err)
		}
		promoted, err := MoveSavedWorkflow("audit", SavedScopeProject, SavedScopeGlobal, dirs)
		if err != nil {
			t.Fatal(err)
		}
		if promoted.Scope != SavedScopeGlobal {
			t.Fatalf("scope = %q", promoted.Scope)
		}
		if _, err := os.Stat(filepath.Join(dirs.ProjectDir, "audit.ts")); !os.IsNotExist(err) {
			t.Fatalf("project file should be gone: %v", err)
		}
		read, err := ReadSavedWorkflowInScope("audit", SavedScopeGlobal, dirs)
		if err != nil || read.Script != "return 1;" {
			t.Fatalf("read=%v err=%v", read, err)
		}
		if _, err := MoveSavedWorkflow("audit", SavedScopeGlobal, SavedScopeProject, dirs); err != nil {
			t.Fatal(err)
		}
		read, err = ReadSavedWorkflowInScope("audit", SavedScopeProject, dirs)
		if err != nil || read.Script != "return 1;" {
			t.Fatalf("read=%v err=%v", read, err)
		}
	})

	t.Run("refuses a move onto an existing name, leaving both files intact", func(t *testing.T) {
		_, dirs := newSavedTestDirs(t)
		if _, err := SaveWorkflow("audit", "return 1;", SavedScopeProject, dirs, SaveWorkflowOptions{}); err != nil {
			t.Fatal(err)
		}
		if _, err := SaveWorkflow("audit", "return 2;", SavedScopeGlobal, dirs, SaveWorkflowOptions{}); err != nil {
			t.Fatal(err)
		}
		_, err := MoveSavedWorkflow("audit", SavedScopeProject, SavedScopeGlobal, dirs)
		if err == nil || !strings.Contains(err.Error(), "already exists in global scope") {
			t.Fatalf("err = %v", err)
		}
		project, err := ReadSavedWorkflowInScope("audit", SavedScopeProject, dirs)
		if err != nil || project.Script != "return 1;" {
			t.Fatalf("project=%v err=%v", project, err)
		}
		global, err := ReadSavedWorkflowInScope("audit", SavedScopeGlobal, dirs)
		if err != nil || global.Script != "return 2;" {
			t.Fatalf("global=%v err=%v", global, err)
		}
	})

	t.Run("rejects path traversal in every management operation", func(t *testing.T) {
		_, dirs := newSavedTestDirs(t)
		for _, name := range []string{"../secret", "a/b", "..", "/etc/passwd"} {
			if err := DeleteSavedWorkflow(name, SavedScopeProject, dirs); err == nil || !strings.Contains(err.Error(), "Invalid workflow name") {
				t.Fatalf("delete %q: %v", name, err)
			}
			if _, err := MoveSavedWorkflow(name, SavedScopeProject, SavedScopeGlobal, dirs); err == nil || !strings.Contains(err.Error(), "Invalid workflow name") {
				t.Fatalf("move %q: %v", name, err)
			}
			if _, err := ReadSavedWorkflowInScope(name, SavedScopeGlobal, dirs); err == nil || !strings.Contains(err.Error(), "Invalid workflow name") {
				t.Fatalf("read %q: %v", name, err)
			}
		}
	})
}

func TestSaveWorkflowOverwriteAndSymlinkGuards(t *testing.T) {
	t.Run("refuses to overwrite without opt-in, replaces with it", func(t *testing.T) {
		_, dirs := newSavedTestDirs(t)
		if _, err := SaveWorkflow("audit", "return 1;", SavedScopeProject, dirs, SaveWorkflowOptions{}); err != nil {
			t.Fatal(err)
		}
		_, err := SaveWorkflow("audit", "return 2;", SavedScopeProject, dirs, SaveWorkflowOptions{})
		if err == nil || !strings.Contains(err.Error(), "already exists in project scope") {
			t.Fatalf("err = %v", err)
		}
		read, err := ReadSavedWorkflowInScope("audit", SavedScopeProject, dirs)
		if err != nil || read.Script != "return 1;" {
			t.Fatalf("read=%v err=%v", read, err)
		}
		if _, err := SaveWorkflow("audit", "return 2;", SavedScopeProject, dirs, SaveWorkflowOptions{Overwrite: true}); err != nil {
			t.Fatal(err)
		}
		read, err = ReadSavedWorkflowInScope("audit", SavedScopeProject, dirs)
		if err != nil || read.Script != "return 2;" {
			t.Fatalf("read=%v err=%v", read, err)
		}
	})

	t.Run("refuses to write through a symlinked target file", func(t *testing.T) {
		root, dirs := newSavedTestDirs(t)
		outside := filepath.Join(root, "outside.ts")
		if err := os.WriteFile(outside, []byte("precious"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(dirs.ProjectDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(dirs.ProjectDir, "audit.ts")); err != nil {
			t.Skipf("symlinks unsupported: %v", err)
		}
		_, err := SaveWorkflow("audit", "return 1;", SavedScopeProject, dirs, SaveWorkflowOptions{Overwrite: true})
		if err == nil || !strings.Contains(err.Error(), "symbolic link") {
			t.Fatalf("err = %v", err)
		}
		content, err := os.ReadFile(outside)
		if err != nil || string(content) != "precious" {
			t.Fatalf("outside = %q err=%v", content, err)
		}
	})

	t.Run("refuses a symlinked workflows directory", func(t *testing.T) {
		root, dirs := newSavedTestDirs(t)
		elsewhere := filepath.Join(root, "elsewhere")
		if err := os.MkdirAll(elsewhere, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(dirs.ProjectDir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(elsewhere, dirs.ProjectDir); err != nil {
			t.Skipf("symlinks unsupported: %v", err)
		}
		_, err := SaveWorkflow("audit", "return 1;", SavedScopeProject, dirs, SaveWorkflowOptions{})
		if err == nil || !strings.Contains(err.Error(), "symbolic link") {
			t.Fatalf("err = %v", err)
		}
		if _, err := os.Stat(filepath.Join(elsewhere, "audit.ts")); !os.IsNotExist(err) {
			t.Fatalf("elsewhere file should not exist: %v", err)
		}
	})
}

func TestSavedWorkflowSymlinkGuardsOnReadDeleteMove(t *testing.T) {
	t.Run("refuses delete/move/read through a symlinked workflows directory", func(t *testing.T) {
		root, dirs := newSavedTestDirs(t)
		elsewhere := filepath.Join(root, "elsewhere")
		if err := os.MkdirAll(elsewhere, 0o755); err != nil {
			t.Fatal(err)
		}
		victim := filepath.Join(elsewhere, "audit.ts")
		if err := os.WriteFile(victim, []byte("return 9;"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(elsewhere, dirs.ProjectDir); err != nil {
			t.Skipf("symlinks unsupported: %v", err)
		}
		if err := DeleteSavedWorkflow("audit", SavedScopeProject, dirs); err == nil || !strings.Contains(err.Error(), "symbolic link") {
			t.Fatalf("delete err = %v", err)
		}
		if _, err := MoveSavedWorkflow("audit", SavedScopeProject, SavedScopeGlobal, dirs); err == nil || !strings.Contains(err.Error(), "symbolic link") {
			t.Fatalf("move err = %v", err)
		}
		if _, err := ReadSavedWorkflowInScope("audit", SavedScopeProject, dirs); err == nil || !strings.Contains(err.Error(), "symbolic link") {
			t.Fatalf("read err = %v", err)
		}
		if all := ListAllSavedWorkflows(dirs); len(all) != 0 {
			t.Fatalf("list = %v, want empty", all)
		}
		content, err := os.ReadFile(victim)
		if err != nil || string(content) != "return 9;" {
			t.Fatalf("victim = %q err=%v", content, err)
		}
	})

	t.Run("refuses delete/move/read of a symlinked workflow file", func(t *testing.T) {
		root, dirs := newSavedTestDirs(t)
		outside := filepath.Join(root, "outside.ts")
		if err := os.WriteFile(outside, []byte("precious"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(dirs.ProjectDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(dirs.ProjectDir, "audit.ts")); err != nil {
			t.Skipf("symlinks unsupported: %v", err)
		}
		if err := DeleteSavedWorkflow("audit", SavedScopeProject, dirs); err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Fatalf("delete err = %v", err)
		}
		if _, err := MoveSavedWorkflow("audit", SavedScopeProject, SavedScopeGlobal, dirs); err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Fatalf("move err = %v", err)
		}
		if _, err := ReadSavedWorkflowInScope("audit", SavedScopeProject, dirs); err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Fatalf("read err = %v", err)
		}
		if all := ListAllSavedWorkflows(dirs); len(all) != 0 {
			t.Fatalf("list = %v, want empty", all)
		}
		content, err := os.ReadFile(outside)
		if err != nil || string(content) != "precious" {
			t.Fatalf("outside = %q err=%v", content, err)
		}
	})
}
