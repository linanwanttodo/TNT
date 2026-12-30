// 评审工作树创建/清理的 parity 测试。
// 来源：extensions/cli/src/commands/review/worktree.test.ts
package review

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func makeWorktreeRepo(t *testing.T) (repo, baseSha, featureSha string) {
	t.Helper()
	repo = t.TempDir()
	gitIn(t, repo, "init", "-b", "main")
	gitIn(t, repo, "config", "user.email", "t@t")
	gitIn(t, repo, "config", "user.name", "T")
	// GitHub 的 Windows runner 全局开了 core.autocrlf=true，会把 checkout 变 CRLF；
	// 固定它，让断言只关于工作树的提交，而不依赖 runner 的 git 默认值。
	gitIn(t, repo, "config", "core.autocrlf", "false")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "a.txt")
	gitIn(t, repo, "commit", "-m", "base")
	baseSha = gitIn(t, repo, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\nfeature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "commit", "-am", "feature")
	featureSha = gitIn(t, repo, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\nfeature\nlocal\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo, baseSha, featureSha
}

func TestCreateWorktree(t *testing.T) {
	t.Run("carries an untracked file with a non-ascii name into the worktree", func(t *testing.T) {
		repo, _, _ := makeWorktreeRepo(t)
		t.Chdir(repo)
		name := string(rune(0x6d4b)) + string(rune(0x8bd5)) + ".ts"
		// git 默认会把这种名字转义成无法再打开的字符串，复制失败又悄无声息。
		gitIn(t, repo, "config", "core.quotepath", "true")
		if err := os.WriteFile(filepath.Join(repo, name), []byte("export const draft = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		worktree, err := CreateWorktree(context.Background(), 9, WorktreeOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer CleanupWorktree(context.Background(), worktree)
		content, err := os.ReadFile(filepath.Join(worktree, name))
		if err != nil {
			t.Fatalf("worktree missing %s: %v", name, err)
		}
		if !strings.Contains(string(content), "draft = 1") {
			t.Fatalf("content = %q", content)
		}
	})

	t.Run("mirrors the working tree into a worktree at HEAD by default", func(t *testing.T) {
		repo, _, _ := makeWorktreeRepo(t)
		t.Chdir(repo)

		worktree, err := CreateWorktree(context.Background(), 7, WorktreeOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer CleanupWorktree(context.Background(), worktree)
		content, err := os.ReadFile(filepath.Join(worktree, "a.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(content), "local") {
			t.Fatalf("content = %q", content)
		}
	})

	t.Run("pins the worktree to a commit and keeps the later working tree out", func(t *testing.T) {
		repo, baseSha, _ := makeWorktreeRepo(t)
		t.Chdir(repo)

		include := false
		// 不用 HEAD：钉 HEAD 即使 ref 被忽略也会通过。
		worktree, err := CreateWorktree(context.Background(), 8, WorktreeOptions{Ref: baseSha, IncludeWorkingTree: &include})
		if err != nil {
			t.Fatal(err)
		}
		defer CleanupWorktree(context.Background(), worktree)
		content, err := os.ReadFile(filepath.Join(worktree, "a.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if string(content) != "one\n" {
			t.Fatalf("content = %q", content)
		}
	})

	t.Run("rejects a ref that git would parse as an option", func(t *testing.T) {
		// ref 可能来自外部；以 "-" 开头会在 `worktree add` 命令行上造成 argv 注入。
		if _, err := CreateWorktree(context.Background(), 11, WorktreeOptions{Ref: "--upload-pack=/tmp/evil"}); err == nil || !strings.Contains(err.Error(), "must not start with '-'") {
			t.Fatalf("err = %v", err)
		}
		if _, err := CreateWorktree(context.Background(), 12, WorktreeOptions{Ref: "-b"}); err == nil || !strings.Contains(err.Error(), "must not start with '-'") {
			t.Fatalf("err = %v", err)
		}
	})
}
