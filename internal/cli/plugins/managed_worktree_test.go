// 受管 worktree 的 ref 校验测试：以 "-" 开头的 ref 必须在任何 git 调用之前被拒绝，
// 否则 git 会把它当成选项（argv 注入）。
//
// 来源：extensions/cli/src/plugins/managedWorktree.test.ts
package plugins

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateManagedWorktreeRefValidation(t *testing.T) {
	notARepo := filepath.Join(t.TempDir(), "tnt-not-a-repo")

	t.Run("rejects a ref that git would parse as an option", func(t *testing.T) {
		for _, ref := range []string{"--upload-pack=/tmp/evil", "-b"} {
			_, err := CreateManagedWorktree(CreateManagedWorktreeOptions{
				WorkspacePath: notARepo,
				Ref:           ref,
			})
			var worktreeErr *ManagedWorktreeError
			if !errors.As(err, &worktreeErr) {
				t.Fatalf("ref %q: expected *ManagedWorktreeError, got %v", ref, err)
			}
			if worktreeErr.Code != "invalid-ref" {
				t.Fatalf("ref %q: code = %q, want invalid-ref", ref, worktreeErr.Code)
			}
		}
	})

	t.Run("rejects a ref starting with '-' before resolving the workspace", func(t *testing.T) {
		// 校验发生在 resolveGitContext 之前，所以工作区根本不是仓库时也照样报 invalid-ref。
		_, err := CreateManagedWorktree(CreateManagedWorktreeOptions{
			WorkspacePath: notARepo,
			Ref:           "--shared=whatever",
		})
		var worktreeErr *ManagedWorktreeError
		if !errors.As(err, &worktreeErr) {
			t.Fatalf("expected *ManagedWorktreeError, got %v", err)
		}
		if !strings.Contains(worktreeErr.Message, "must not start with '-'") {
			t.Fatalf("message = %q, want substring \"must not start with '-'\"", worktreeErr.Message)
		}
		if worktreeErr.Detail != "--shared=whatever" {
			t.Fatalf("detail = %q, want %q", worktreeErr.Detail, "--shared=whatever")
		}
	})
}
