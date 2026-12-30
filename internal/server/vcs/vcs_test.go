// 文件说明：测试版本控制状态、差异、分支与 PR 列表在真实 Git 仓库及环境变量配置下的行为。
package vcs

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runGit 在指定目录执行 git 命令，失败时使测试失败，返回合并输出。
func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// initRepo 创建临时 Git 仓库并提交初始 README.md，同时设置工作区环境变量。
func initRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("BAREZEN_WORKSPACE", dir)
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "config", "user.email", "test@example.com")
	runGit(t, dir, "config", "user.name", "Test User")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("line one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "README.md")
	runGit(t, dir, "commit", "-q", "-m", "initial")
	return dir
}

// TestStatusReportsModifiedFile 验证工作区干净时无变更，修改文件后能报告路径、状态与增删行数。
func TestStatusReportsModifiedFile(t *testing.T) {
	dir := initRepo(t)

	status := Status()
	if !status.IsRepo {
		t.Fatalf("expected git repo, got %+v", status)
	}
	if len(status.Files) != 0 {
		t.Fatalf("expected clean workspace, got %+v", status.Files)
	}

	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("line one\nline two\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	status = Status()
	if len(status.Files) != 1 {
		t.Fatalf("expected one changed file, got %+v", status.Files)
	}
	f := status.Files[0]
	if f.Path != "README.md" {
		t.Fatalf("path = %q, want README.md", f.Path)
	}
	if f.Status != "M" {
		t.Fatalf("status = %q, want M", f.Status)
	}
	if f.Additions != 1 || f.Deletions != 0 {
		t.Fatalf("stats = +%d -%d, want +1 -0", f.Additions, f.Deletions)
	}
}

// TestStatusReportsUntrackedAndStaged 验证未跟踪文件与已暂存文件的识别及新增行数统计。
func TestStatusReportsUntrackedAndStaged(t *testing.T) {
	dir := initRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("a\nb\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	status := Status()
	if len(status.Files) != 1 || status.Files[0].Path != "new.txt" || !status.Files[0].Untracked {
		t.Fatalf("unexpected untracked status: %+v", status.Files)
	}
	if status.Files[0].Additions != 3 {
		t.Fatalf("untracked additions = %d, want 3", status.Files[0].Additions)
	}

	runGit(t, dir, "add", "new.txt")
	status = Status()
	if len(status.Files) != 1 || !status.Files[0].Staged || status.Files[0].Status != "A" {
		t.Fatalf("unexpected staged status: %+v", status.Files)
	}
	if status.Files[0].Additions != 3 {
		t.Fatalf("staged additions = %d, want 3", status.Files[0].Additions)
	}
}

// TestDiff 验证已跟踪文件修改与未跟踪文件的差异输出，并确保越界路径返回空差异。
func TestDiff(t *testing.T) {
	dir := initRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("line one\nline two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	diff, err := Diff("README.md")
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	if !strings.Contains(diff, "+line two") {
		t.Fatalf("diff missing added line:\n%s", diff)
	}

	if err := os.WriteFile(filepath.Join(dir, "fresh.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	diff, err = Diff("fresh.txt")
	if err != nil {
		t.Fatalf("Diff untracked: %v", err)
	}
	if !strings.Contains(diff, "+hello") {
		t.Fatalf("untracked diff missing content:\n%s", diff)
	}

	if diff, _ := Diff("../outside"); diff != "" {
		t.Fatalf("expected empty diff for escaping path, got %q", diff)
	}
}

// TestBranches 验证分支列表能正确标记当前分支。
func TestBranches(t *testing.T) {
	initRepo(t)
	runGit(t, WorkspaceRoot(), "checkout", "-q", "-b", "feature/x")
	branches, err := Branches()
	if err != nil {
		t.Fatalf("Branches: %v", err)
	}
	if len(branches) != 2 {
		t.Fatalf("expected 2 branches, got %+v", branches)
	}
	foundCurrent := false
	for _, b := range branches {
		if b.Name == "feature/x" && b.Current {
			foundCurrent = true
		}
		if b.Name == "feature/x" && !b.Current {
			t.Fatalf("feature/x should be current")
		}
	}
	if !foundCurrent {
		t.Fatalf("current branch not reported: %+v", branches)
	}
}

// TestNonRepoDegradesGracefully 验证非仓库目录下状态、差异与分支接口优雅降级为空结果。
func TestNonRepoDegradesGracefully(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BAREZEN_WORKSPACE", dir)
	status := Status()
	if status.IsRepo {
		t.Fatalf("expected non-repo status, got %+v", status)
	}
	if status.Files == nil || len(status.Files) != 0 {
		t.Fatalf("expected empty non-nil files list, got %#v", status.Files)
	}
	if diff, err := Diff("anything"); err != nil || diff != "" {
		t.Fatalf("expected empty diff, got %q, %v", diff, err)
	}
	branches, err := Branches()
	if err != nil || len(branches) != 0 {
		t.Fatalf("expected no branches, got %+v, %v", branches, err)
	}
}

// TestPullRequestsFromEnv 验证从环境变量读取多种格式 PR 列表及非法 JSON 的空列表回退。
func TestPullRequestsFromEnv(t *testing.T) {
	t.Setenv("BAREZEN_REVIEW_PRS", "")
	t.Setenv("BAREZEN_PRS", "")
	if prs := PullRequests(); prs == nil || len(prs) != 0 {
		t.Fatalf("expected empty non-nil pr list, got %#v", prs)
	}

	t.Setenv("BAREZEN_REVIEW_PRS", `[{"number":42,"title":"Add review tab","repository":"barezen/link","state":"open","branch":"feat/review","base":"main"}]`)
	prs := PullRequests()
	if len(prs) != 1 || prs[0].Number != 42 || prs[0].Title != "Add review tab" || prs[0].Repository != "barezen/link" {
		t.Fatalf("unexpected prs: %+v", prs)
	}

	t.Setenv("BAREZEN_REVIEW_PRS", `{"prs":[{"number":1,"title":"One"}]}`)
	if prs = PullRequests(); len(prs) != 1 || prs[0].Title != "One" {
		t.Fatalf("wrapped prs not parsed: %+v", prs)
	}

	t.Setenv("BAREZEN_REVIEW_PRS", `not json`)
	if prs = PullRequests(); len(prs) != 0 {
		t.Fatalf("invalid json should yield empty list, got %+v", prs)
	}
}
