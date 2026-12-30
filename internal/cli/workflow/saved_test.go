// 文件用途：已保存 workflow 测试（1:1 翻译自 saved.test.ts）：项目与全局发现、
// 项目遮蔽全局、文件名优先于 meta.name、保存时拒绝不一致的 meta.name、拒绝
// 可能逃出目录的名字。
//
// 来源：extensions/cli/src/workflow/saved.test.ts
package workflow

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	coreworkflow "github.com/linanwanttodo/TNT/internal/core/workflow"
)

func writeSavedWorkflow(t *testing.T, dir, name, script string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".ts"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
}

func savedWorkflowTestDirs(t *testing.T) coreworkflow.SavedWorkflowDirs {
	t.Helper()
	root := t.TempDir()
	return coreworkflow.SavedWorkflowDirs{
		ProjectDir:    filepath.Join(root, "project"),
		GlobalDirPath: filepath.Join(root, "global"),
	}
}

func TestSavedWorkflowsDiscoverProjectAndGlobal(t *testing.T) {
	dirs := savedWorkflowTestDirs(t)
	writeSavedWorkflow(t, dirs.GlobalDirPath, "audit", `export const meta = { name: "audit", description: "global" };`+"\nreturn 1;")
	writeSavedWorkflow(t, dirs.ProjectDir, "audit", `export const meta = { name: "audit", description: "project", phases: ["scan"] };`+"\nreturn 2;")
	writeSavedWorkflow(t, dirs.GlobalDirPath, "only-global", "return 3;")
	writeSavedWorkflow(t, dirs.ProjectDir, "notes", "return 4;")
	if err := os.WriteFile(filepath.Join(dirs.ProjectDir, "ignore.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	listed := coreworkflow.ListSavedWorkflows(dirs)
	names := make([]string, 0, len(listed))
	for _, workflow := range listed {
		names = append(names, workflow.Name)
	}
	want := []string{"audit", "notes", "only-global"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	var audit *coreworkflow.SavedWorkflow
	for i := range listed {
		if listed[i].Name == "audit" {
			audit = &listed[i]
			break
		}
	}
	if audit == nil {
		t.Fatal("audit not listed")
	}
	if audit.Scope != coreworkflow.SavedScopeProject {
		t.Fatalf("scope = %s", audit.Scope)
	}
	if audit.Meta == nil || audit.Meta.Description != "project" {
		t.Fatalf("meta = %#v", audit.Meta)
	}
	if !reflect.DeepEqual(audit.Meta.Phases, []string{"scan"}) {
		t.Fatalf("phases = %v", audit.Meta.Phases)
	}
	script, err := coreworkflow.ReadSavedWorkflow("audit", dirs)
	if err != nil || script == nil || !strings.Contains(script.Script, "return 2") {
		t.Fatalf("script=%v err=%v", script, err)
	}
	missing, err := coreworkflow.ReadSavedWorkflow("missing", dirs)
	if err != nil || missing != nil {
		t.Fatalf("missing=%v err=%v", missing, err)
	}
}

func TestSavedWorkflowsTreatFileNameAsAuthoritative(t *testing.T) {
	dirs := savedWorkflowTestDirs(t)
	writeSavedWorkflow(t, dirs.ProjectDir, "renamed", `export const meta = { name: "original" };`+"\nreturn 1;")
	found, err := coreworkflow.ReadSavedWorkflow("renamed", dirs)
	if err != nil || found == nil {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if found.Name != "renamed" {
		t.Fatalf("name = %s", found.Name)
	}
	if found.Meta == nil || found.Meta.Name != "renamed" {
		t.Fatalf("meta = %#v", found.Meta)
	}
}

func TestSavedWorkflowsSaveAndRejectMismatchedMetaName(t *testing.T) {
	dirs := savedWorkflowTestDirs(t)
	saved, err := coreworkflow.SaveWorkflow(
		"mine",
		`export const meta = { name: "mine" };`+"\nreturn 1;",
		coreworkflow.SavedScopeGlobal,
		dirs,
		coreworkflow.SaveWorkflowOptions{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Scope != coreworkflow.SavedScopeGlobal {
		t.Fatalf("scope = %s", saved.Scope)
	}
	found, err := coreworkflow.ReadSavedWorkflow("mine", dirs)
	if err != nil || found == nil || !strings.Contains(found.Script, "return 1") {
		t.Fatalf("found=%v err=%v", found, err)
	}
	_, err = coreworkflow.SaveWorkflow(
		"other",
		`export const meta = { name: "mine" };`+"\nreturn 1;",
		coreworkflow.SavedScopeProject,
		dirs,
		coreworkflow.SaveWorkflowOptions{},
	)
	if err == nil || !strings.Contains(err.Error(), "does not match the file name") {
		t.Fatalf("err = %v", err)
	}
}

func TestSavedWorkflowsRejectEscapingNames(t *testing.T) {
	dirs := savedWorkflowTestDirs(t)
	if _, err := coreworkflow.ReadSavedWorkflow("../secret", dirs); err == nil || !strings.Contains(err.Error(), "Invalid workflow name") {
		t.Fatalf("read err = %v", err)
	}
	if _, err := coreworkflow.SaveWorkflow("a/b", "return 1;", coreworkflow.SavedScopeProject, dirs, coreworkflow.SaveWorkflowOptions{}); err == nil || !strings.Contains(err.Error(), "Invalid workflow name") {
		t.Fatalf("save err = %v", err)
	}
}
