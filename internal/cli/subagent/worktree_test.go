// 文件用途：子代理 worktree 隔离测试（1:1 翻译自 worktree.test.ts）：创建独立
// checkout 并在清理后删除，主工作区未提交改动不受影响。
//
// 来源：extensions/cli/src/subagent/worktree.test.ts
package subagent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/subagent"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func runGitTest(t *testing.T, args ...string) {
	t.Helper()
	command := exec.Command("git", args...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}

func TestSubagentWorktreeCreatesIndependentCheckoutAndCleansUp(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required for worktree isolation")
	}
	root := t.TempDir()
	runGitTest(t, "init", root)
	runGitTest(t, "-C", root, "config", "core.autocrlf", "false")
	runGitTest(t, "-C", root, "config", "user.email", "test@example.com")
	runGitTest(t, "-C", root, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(root, "file.txt"), []byte("committed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, "-C", root, "add", "file.txt")
	runGitTest(t, "-C", root, "commit", "-m", "initial")

	if err := os.WriteFile(filepath.Join(root, "file.txt"), []byte("uncommitted\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	worktree := util.RunInWorkspaceScope(context.Background(), root, func(ctx context.Context) string {
		created, err := subagent.CreateSubagentWorktree(ctx)
		if err != nil {
			t.Fatalf("create worktree: %v", err)
		}
		return created
	})
	if worktree == root {
		t.Fatal("worktree equals root")
	}
	content, err := os.ReadFile(filepath.Join(worktree, "file.txt"))
	if err != nil || string(content) != "committed\n" {
		t.Fatalf("worktree file = %q err=%v", content, err)
	}
	if err := os.WriteFile(filepath.Join(worktree, "file.txt"), []byte("child change\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rootContent, err := os.ReadFile(filepath.Join(root, "file.txt"))
	if err != nil || string(rootContent) != "uncommitted\n" {
		t.Fatalf("root file = %q err=%v", rootContent, err)
	}
	util.RunInWorkspaceScope(context.Background(), root, func(ctx context.Context) string {
		subagent.CleanupSubagentWorktree(ctx, worktree)
		return ""
	})
	if _, err := os.Stat(worktree); !os.IsNotExist(err) {
		t.Fatalf("worktree still exists: %v", err)
	}
	rootContent, err = os.ReadFile(filepath.Join(root, "file.txt"))
	if err != nil || strings.TrimSpace(string(rootContent)) != "uncommitted" {
		t.Fatalf("root file after cleanup = %q err=%v", rootContent, err)
	}
}
