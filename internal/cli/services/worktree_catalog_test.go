// worktree 目录清单测试：列出仓库 checkout、定位当前 checkout、切换与拒绝非 checkout 路径。
//
// 来源：extensions/cli/src/services/worktreeCatalog.test.ts
package services

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

func runGit(t *testing.T, cwd string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = cwd
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v (%s)", args, err, output)
	}
}

func TestTheCheckoutsAProcessCanWorkIn(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(i18n.LocaleEn) })

	startDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	root := t.TempDir()
	main := filepath.Join(root, "main")
	linked := filepath.Join(root, "linked")
	if err := os.MkdirAll(main, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	runGit(t, main, "init", "-b", "main")
	runGit(t, main, "config", "user.email", "test@example.com")
	runGit(t, main, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(main, "file.txt"), []byte("content\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	runGit(t, main, "add", "file.txt")
	runGit(t, main, "commit", "-m", "first")
	runGit(t, main, "worktree", "add", "-b", "side", linked)

	t.Cleanup(func() {
		_ = os.Chdir(startDir)
	})
	chdir := func(t *testing.T, dir string) {
		t.Helper()
		if err := os.Chdir(dir); err != nil {
			t.Fatalf("chdir %s: %v", dir, err)
		}
	}
	chdir(t, main)

	t.Run("lists every checkout of the repository it is standing in", func(t *testing.T) {
		worktrees := ListCheckouts()
		branches := map[string]bool{}
		for _, worktree := range worktrees {
			if worktree.Branch != nil {
				branches[*worktree.Branch] = true
			}
		}
		if !branches["main"] || !branches["side"] {
			t.Fatalf("branches = %v, want main and side", branches)
		}
	})

	t.Run("names the checkout the process is standing in", func(t *testing.T) {
		checkout := CurrentCheckout()
		if checkout == nil || !coreutil.SameDirectory(checkout.Path, main) {
			t.Fatalf("currentCheckout = %+v, want %s", checkout, main)
		}
	})

	t.Run("still names it from a directory inside the checkout", func(t *testing.T) {
		nested := filepath.Join(main, "deep", "er")
		if err := os.MkdirAll(nested, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		t.Cleanup(func() { _ = os.Chdir(main) })
		chdir(t, nested)
		checkout := CurrentCheckout()
		if checkout == nil || !coreutil.SameDirectory(checkout.Path, main) {
			t.Fatalf("currentCheckout = %+v, want %s", checkout, main)
		}
		_ = os.Chdir(main)
	})

	t.Run("says nothing when the process is not in a repository", func(t *testing.T) {
		loose := t.TempDir()
		defer func() { _ = os.Chdir(main) }()
		chdir(t, loose)
		if got := ListCheckouts(); len(got) != 0 {
			t.Fatalf("listCheckouts = %+v, want empty", got)
		}
		if got := CurrentCheckout(); got != nil {
			t.Fatalf("currentCheckout = %+v, want nil", got)
		}
	})

	t.Run("moves the process into another checkout", func(t *testing.T) {
		defer func() { _ = os.Chdir(main) }()
		moved, err := MoveToCheckout(linked)
		if err != nil {
			t.Fatalf("MoveToCheckout: %v", err)
		}
		if moved.Branch == nil || *moved.Branch != "side" {
			t.Fatalf("branch = %v, want side", moved.Branch)
		}
		cwd, _ := os.Getwd()
		if !coreutil.SameDirectory(cwd, linked) {
			t.Fatalf("cwd = %s, want %s", cwd, linked)
		}
		checkout := CurrentCheckout()
		if checkout == nil || !coreutil.SameDirectory(checkout.Path, linked) {
			t.Fatalf("currentCheckout = %+v, want %s", checkout, linked)
		}
	})

	t.Run("refuses a directory that is not one of the repository's checkouts", func(t *testing.T) {
		defer func() { _ = os.Chdir(main) }()
		chdir(t, main)
		elsewhere := t.TempDir()
		_, err := MoveToCheckout(elsewhere)
		if err == nil {
			t.Fatalf("MoveToCheckout succeeded, want error")
		}
		if !regexp.MustCompile(`(?i)side|main|worktree`).MatchString(err.Error()) {
			t.Fatalf("error = %q, want it to mention side|main|worktree", err.Error())
		}
		cwd, _ := os.Getwd()
		if strings.TrimSpace(cwd) == "" || !coreutil.SameDirectory(cwd, main) {
			t.Fatalf("cwd = %s, want %s", cwd, main)
		}
	})

	_ = os.Chdir(startDir)
}
