// git 分支展示相关端到端测试：仓库/非仓库/游离 HEAD/特殊分支名，以及 --help 在仓库里照常工作。
// 来源：extensions/cli/e2e/git-branch-display.test.ts
package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/utils"
)

func gitTestConfig() string {
	return `name: Test Assistant
version: 1.0.0
schema: v1
models:
  - name: gpt-4
    model: gpt-4
    provider: openai
` + fixtureApiKeyLine("    ", fixtureKey("default")) + `
    roles:
      - chat`
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Skipf("git %s 失败：%v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func initGitRepo(t *testing.T, dir string) {
	t.Helper()
	runGit(t, dir, "init")
	runGit(t, dir, "config", "user.email", "test@example.com")
	runGit(t, dir, "config", "user.name", "Test User")
}

func writeFileT(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestGitBranchDisplayInRepository(t *testing.T) {
	ctx := createTestContext(t)
	t.Chdir(ctx.TestDir)

	initGitRepo(t, ctx.TestDir)
	writeFileT(t, filepath.Join(ctx.TestDir, "test.txt"), "test content")
	runGit(t, ctx.TestDir, "add", ".")
	runGit(t, ctx.TestDir, "commit", "-m", "Initial commit")
	runGit(t, ctx.TestDir, "checkout", "-b", "feature/test-branch")
	createTestConfig(t, ctx, gitTestConfig())

	result := runCLI(t, ctx, CLIRunOptions{
		Args:    []string{"--config", ctx.ConfigPath, "--help"},
		Timeout: 20_000_000_000,
	})
	if result.ExitCode != 0 {
		t.Fatalf("exit code = %d, want 0", result.ExitCode)
	}
	if !strings.Contains(result.Stdout, "TNT") {
		t.Errorf("stdout missing \"TNT\": %q", result.Stdout)
	}

	utils.ResetGitBranchCache()
	branch := utils.GetGitBranch()
	if branch == nil || *branch != "feature/test-branch" {
		t.Errorf("GetGitBranch() = %v, want \"feature/test-branch\"", branch)
	}
}

func TestGitBranchDisplayNonGitDirectory(t *testing.T) {
	ctx := createTestContext(t)
	t.Chdir(ctx.TestDir)
	createTestConfig(t, ctx, gitTestConfig())

	if utils.IsGitRepo() {
		t.Fatalf("IsGitRepo() = true for temp dir")
	}
	if utils.GetGitBranch() != nil {
		t.Fatalf("GetGitBranch() = %v, want nil", utils.GetGitBranch())
	}

	result := runCLI(t, ctx, CLIRunOptions{
		Args:    []string{"--help"},
		Timeout: 20_000_000_000,
	})
	if result.ExitCode != 0 {
		t.Fatalf("exit code = %d, want 0", result.ExitCode)
	}
	if !strings.Contains(result.Stdout, "TNT") {
		t.Errorf("stdout missing \"TNT\": %q", result.Stdout)
	}
}

func TestGitBranchDisplayDetachedHead(t *testing.T) {
	ctx := createTestContext(t)
	t.Chdir(ctx.TestDir)

	initGitRepo(t, ctx.TestDir)
	writeFileT(t, filepath.Join(ctx.TestDir, "test.txt"), "test content")
	runGit(t, ctx.TestDir, "add", ".")
	runGit(t, ctx.TestDir, "commit", "-m", "Initial commit")
	writeFileT(t, filepath.Join(ctx.TestDir, "test2.txt"), "test content 2")
	runGit(t, ctx.TestDir, "add", ".")
	runGit(t, ctx.TestDir, "commit", "-m", "Second commit")
	firstCommit := runGit(t, ctx.TestDir, "rev-list", "--max-count=1", "--reverse", "HEAD")
	runGit(t, ctx.TestDir, "checkout", firstCommit)

	utils.ResetGitBranchCache()
	if !utils.IsGitRepo() {
		t.Fatal("IsGitRepo() = false, want true")
	}
	// 游离 HEAD 下 git branch --show-current 输出空串，函数把它转成 nil。
	if branch := utils.GetGitBranch(); branch != nil {
		t.Errorf("GetGitBranch() = %v, want nil", *branch)
	}
}

func TestGitBranchDisplaySpecialBranchName(t *testing.T) {
	ctx := createTestContext(t)
	t.Chdir(ctx.TestDir)

	initGitRepo(t, ctx.TestDir)
	writeFileT(t, filepath.Join(ctx.TestDir, "test.txt"), "test content")
	runGit(t, ctx.TestDir, "add", ".")
	runGit(t, ctx.TestDir, "commit", "-m", "Initial commit")
	const specialBranchName = "feature/fix-123_with-dashes.and.dots"
	runGit(t, ctx.TestDir, "checkout", "-b", specialBranchName)

	utils.ResetGitBranchCache()
	branch := utils.GetGitBranch()
	if branch == nil || *branch != specialBranchName {
		t.Errorf("GetGitBranch() = %v, want %q", branch, specialBranchName)
	}
}

func TestGitBranchDisplayResponsiveRepoText(t *testing.T) {
	t.Skip("shortcut: useTUIChatHooks 的 getResponsiveRepoText/getRepoUrlText 属 TUI 批次（20），尚未落盘；落盘后补两例断言（均应返回空串）")
}
