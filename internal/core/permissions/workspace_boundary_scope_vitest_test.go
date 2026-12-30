// 额外工作区目录（ACP 附加根）的作用域测试。
//
// 来源：core/permissions/workspaceBoundaryScope.vitest.ts
package permissions

import (
	"path/filepath"
	"testing"
)

func TestAdditionalWorkspaceDirectories(t *testing.T) {
	extra := t.TempDir()
	outside := t.TempDir()
	defer SetAdditionalWorkspaceDirectories(nil)

	SetAdditionalWorkspaceDirectories([]string{extra})
	if !IsWithinWorkspace(filepath.Join(extra, "nested", "file.ts"), "") {
		t.Fatal("extra root should be treated as workspace")
	}
	if IsWithinWorkspace(filepath.Join(outside, "file.ts"), "") {
		t.Fatal("outside path should not be workspace")
	}

	SetAdditionalWorkspaceDirectories([]string{})
	if IsWithinWorkspace(filepath.Join(extra, "file.ts"), "") {
		t.Fatal("cleared extra root should no longer be workspace")
	}
}

func TestAdditionalRootsNotAppliedWithExplicitRoot(t *testing.T) {
	extra := t.TempDir()
	custom := t.TempDir()
	defer SetAdditionalWorkspaceDirectories(nil)

	SetAdditionalWorkspaceDirectories([]string{extra})
	if IsWithinWorkspace(filepath.Join(extra, "file.ts"), custom) {
		t.Fatal("explicit root must not inherit extra roots")
	}
}
