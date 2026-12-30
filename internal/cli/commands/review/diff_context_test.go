// diff 目标解析与 git 收集的 parity 测试。
// 来源：extensions/cli/src/commands/review/diffContext.test.ts
package review

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func gitInDir(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	output, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			t.Fatalf("git %v: %v\n%s", args, err, exitErr.Stderr)
		}
		t.Fatalf("git %v: %v", args, err)
	}
	return string(output)
}

// makeDivergedRepo 造一个在 feature 分支上、一次已提交改动加一次未提交改动的仓库，
// 用来区分 branch 与 uncommitted 两种目标。
func makeDivergedRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	gitInDir(t, repo, "init", "-b", "main")
	gitInDir(t, repo, "config", "user.email", "t@t")
	gitInDir(t, repo, "config", "user.name", "T")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitInDir(t, repo, "add", "a.txt")
	gitInDir(t, repo, "commit", "-m", "base")

	gitInDir(t, repo, "checkout", "-b", "feature")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\nfeature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitInDir(t, repo, "commit", "-am", "feature work")

	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\nfeature\nlocal\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo
}

func containsLine(haystack, needle string) bool {
	return strings.Contains(haystack, needle)
}

func containsStringValue(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func TestComputeDiffContext(t *testing.T) {
	t.Run("diffs the branch against the base in the default target", func(t *testing.T) {
		repo := makeDivergedRepo(t)
		t.Chdir(repo)
		context := ComputeDiffContext(ReviewTarget{Kind: ReviewTargetBase, Base: "main"})
		if context.BaseBranch != "main" {
			t.Fatalf("baseBranch = %q", context.BaseBranch)
		}
		if !containsLine(context.Diff, "+feature") || !containsLine(context.Diff, "+local") {
			t.Fatalf("diff = %q", context.Diff)
		}
		if !reflect.DeepEqual(context.ChangedFiles, []string{"a.txt"}) {
			t.Fatalf("changedFiles = %#v", context.ChangedFiles)
		}
	})

	t.Run("diffs only the working tree against HEAD in the uncommitted target", func(t *testing.T) {
		repo := makeDivergedRepo(t)
		t.Chdir(repo)
		context := ComputeDiffContext(ReviewTarget{Kind: ReviewTargetUncommitted})
		if context.BaseBranch != "HEAD" {
			t.Fatalf("baseBranch = %q", context.BaseBranch)
		}
		if !containsLine(context.Diff, "+local") {
			t.Fatalf("diff = %q", context.Diff)
		}
		// 已提交的 feature 工作不属于这个目标。
		if containsLine(context.Diff, "+feature") {
			t.Fatalf("diff unexpectedly contains feature work: %q", context.Diff)
		}
		if !reflect.DeepEqual(context.ChangedFiles, []string{"a.txt"}) {
			t.Fatalf("changedFiles = %#v", context.ChangedFiles)
		}
		if context.Truncated {
			t.Fatal("truncated = true")
		}
	})

	t.Run("reviews a file git is not tracking", func(t *testing.T) {
		repo := makeDivergedRepo(t)
		t.Chdir(repo)
		if err := os.WriteFile(filepath.Join(repo, "scratch.ts"), []byte("export const draft = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		context := ComputeDiffContext(ReviewTarget{Kind: ReviewTargetUncommitted})
		if !containsStringValue(context.ChangedFiles, "scratch.ts") {
			t.Fatalf("changedFiles = %#v", context.ChangedFiles)
		}
		if !containsLine(context.Diff, "+++ b/scratch.ts") || !containsLine(context.Diff, "+export const draft = 1;") {
			t.Fatalf("diff = %q", context.Diff)
		}
		if !containsLine(context.Stat, "1 untracked") {
			t.Fatalf("stat = %q", context.Stat)
		}
	})

	t.Run("names an untracked file it will not print", func(t *testing.T) {
		repo := makeDivergedRepo(t)
		t.Chdir(repo)
		if err := os.WriteFile(filepath.Join(repo, "blob.bin"), []byte{0, 1, 2, 3}, 0o644); err != nil {
			t.Fatal(err)
		}
		context := ComputeDiffContext(ReviewTarget{Kind: ReviewTargetUncommitted})
		if !containsStringValue(context.ChangedFiles, "blob.bin") {
			t.Fatalf("changedFiles = %#v", context.ChangedFiles)
		}
		if !containsLine(context.Diff, "(binary file, not shown)") {
			t.Fatalf("diff = %q", context.Diff)
		}
	})

	t.Run("reads an untracked file whose name is not ascii", func(t *testing.T) {
		repo := makeDivergedRepo(t)
		t.Chdir(repo)
		name := string(rune(0x6d4b)) + string(rune(0x8bd5)) + ".ts"
		line := "export const " + string(rune(0x503c)) + " = 1;"
		// git 默认会转义非 ASCII 路径，转义后的形式无法再打开；没有这个覆盖
		// 中文文件名会被点名但内容永远到不了。
		gitInDir(t, repo, "config", "core.quotepath", "true")
		if err := os.WriteFile(filepath.Join(repo, name), []byte(line+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		context := ComputeDiffContext(ReviewTarget{Kind: ReviewTargetUncommitted})
		if !containsStringValue(context.ChangedFiles, name) {
			t.Fatalf("changedFiles = %#v", context.ChangedFiles)
		}
		if !containsLine(context.Diff, "+"+line) {
			t.Fatalf("diff = %q", context.Diff)
		}
	})

	t.Run("leaves untracked work out of a commit review", func(t *testing.T) {
		repo := makeDivergedRepo(t)
		t.Chdir(repo)
		if err := os.WriteFile(filepath.Join(repo, "scratch.ts"), []byte("export const draft = 1;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		head := strings.TrimSpace(gitInDir(t, repo, "rev-parse", "HEAD"))
		context := ComputeDiffContext(ReviewTarget{Kind: ReviewTargetCommit, Ref: head})
		if !reflect.DeepEqual(context.ChangedFiles, []string{"a.txt"}) {
			t.Fatalf("changedFiles = %#v", context.ChangedFiles)
		}
		if containsLine(context.Diff, "scratch.ts") {
			t.Fatalf("diff unexpectedly contains scratch.ts: %q", context.Diff)
		}
	})

	t.Run("sees a staged change in the uncommitted target", func(t *testing.T) {
		repo := makeDivergedRepo(t)
		t.Chdir(repo)
		gitInDir(t, repo, "add", "a.txt")
		context := ComputeDiffContext(ReviewTarget{Kind: ReviewTargetUncommitted})
		if !containsLine(context.Diff, "+local") {
			t.Fatalf("diff = %q", context.Diff)
		}
	})

	t.Run("reviews one commit as that commit left the tree", func(t *testing.T) {
		repo := makeDivergedRepo(t)
		t.Chdir(repo)
		sha := strings.TrimSpace(gitInDir(t, repo, "rev-parse", "HEAD"))
		context := ComputeDiffContext(ReviewTarget{Kind: ReviewTargetCommit, Ref: sha})
		if context.BaseBranch != sha {
			t.Fatalf("baseBranch = %q", context.BaseBranch)
		}
		if !containsLine(context.Diff, "+feature") {
			t.Fatalf("diff = %q", context.Diff)
		}
		// 提交之后的地面改动不属于这次评审。
		if containsLine(context.Diff, "+local") {
			t.Fatalf("diff unexpectedly contains local: %q", context.Diff)
		}
		if !reflect.DeepEqual(context.ChangedFiles, []string{"a.txt"}) {
			t.Fatalf("changedFiles = %#v", context.ChangedFiles)
		}
	})

	t.Run("reviews a root commit, which has no parent to diff against", func(t *testing.T) {
		repo := t.TempDir()
		gitInDir(t, repo, "init", "-b", "main")
		gitInDir(t, repo, "config", "user.email", "t@t")
		gitInDir(t, repo, "config", "user.name", "T")
		if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitInDir(t, repo, "add", "a.txt")
		gitInDir(t, repo, "commit", "-m", "first")
		t.Chdir(repo)
		sha := strings.TrimSpace(gitInDir(t, repo, "rev-parse", "HEAD"))
		context := ComputeDiffContext(ReviewTarget{Kind: ReviewTargetCommit, Ref: sha})
		if !containsLine(context.Diff, "+one") {
			t.Fatalf("diff = %q", context.Diff)
		}
		if !reflect.DeepEqual(context.ChangedFiles, []string{"a.txt"}) {
			t.Fatalf("changedFiles = %#v", context.ChangedFiles)
		}
	})

	t.Run("reviews an exact range as the range itself defines it", func(t *testing.T) {
		repo := t.TempDir()
		gitInDir(t, repo, "init", "-b", "main")
		gitInDir(t, repo, "config", "user.email", "t@t")
		gitInDir(t, repo, "config", "user.name", "T")
		if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitInDir(t, repo, "add", "a.txt")
		gitInDir(t, repo, "commit", "-m", "first")
		if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\ntwo\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitInDir(t, repo, "commit", "-am", "second")
		t.Chdir(repo)
		context := ComputeDiffContext(ReviewTarget{Kind: ReviewTargetRange, Spec: "HEAD~1..HEAD"})
		if context.BaseBranch != "HEAD~1..HEAD" {
			t.Fatalf("baseBranch = %q", context.BaseBranch)
		}
		if !containsLine(context.Diff, "+two") {
			t.Fatalf("diff = %q", context.Diff)
		}
		if containsLine(context.Diff, "+one") {
			t.Fatalf("diff unexpectedly contains +one: %q", context.Diff)
		}
		if !reflect.DeepEqual(context.ChangedFiles, []string{"a.txt"}) {
			t.Fatalf("changedFiles = %#v", context.ChangedFiles)
		}
	})

	t.Run("leaves the working tree out of a three-dot range", func(t *testing.T) {
		repo := makeDivergedRepo(t)
		t.Chdir(repo)
		context := ComputeDiffContext(ReviewTarget{Kind: ReviewTargetRange, Spec: "main...HEAD"})
		if !containsLine(context.Diff, "+feature") {
			t.Fatalf("diff = %q", context.Diff)
		}
		if containsLine(context.Diff, "+local") {
			t.Fatalf("diff unexpectedly contains +local: %q", context.Diff)
		}
	})
}

func TestWorktreeOptionsForTarget(t *testing.T) {
	t.Run("pins the worktree to the commit and leaves the working tree out", func(t *testing.T) {
		options := WorktreeOptionsForTarget(ReviewTarget{Kind: ReviewTargetCommit, Ref: "abc123"})
		if options.Ref == nil || *options.Ref != "abc123" {
			t.Fatalf("ref = %v", options.Ref)
		}
		if options.IncludeWorkingTree == nil || *options.IncludeWorkingTree {
			t.Fatalf("includeWorkingTree = %v", options.IncludeWorkingTree)
		}
	})

	t.Run("leaves the worktree on the current state for the other targets", func(t *testing.T) {
		for _, target := range []ReviewTarget{
			{Kind: ReviewTargetBase},
			{Kind: ReviewTargetUncommitted},
			// range 没有单一树可钉；它的右侧就是当前代码所在。
			{Kind: ReviewTargetRange, Spec: "a..b"},
		} {
			options := WorktreeOptionsForTarget(target)
			if options.Ref != nil || options.IncludeWorkingTree != nil {
				t.Fatalf("options for %s = %#v", target.Kind, options)
			}
		}
	})
}

func TestReviewTargetFromOptions(t *testing.T) {
	t.Run("defaults to the base target with auto-detection", func(t *testing.T) {
		target, err := ReviewTargetFromOptions(ReviewTargetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if target.Kind != ReviewTargetBase || target.Base != "" {
			t.Fatalf("target = %#v", target)
		}
	})

	t.Run("carries an explicit base", func(t *testing.T) {
		target, err := ReviewTargetFromOptions(ReviewTargetOptions{Base: "develop"})
		if err != nil {
			t.Fatal(err)
		}
		if target.Kind != ReviewTargetBase || target.Base != "develop" {
			t.Fatalf("target = %#v", target)
		}
	})

	t.Run("selects the uncommitted target", func(t *testing.T) {
		target, err := ReviewTargetFromOptions(ReviewTargetOptions{Uncommitted: true})
		if err != nil {
			t.Fatal(err)
		}
		if target.Kind != ReviewTargetUncommitted {
			t.Fatalf("target = %#v", target)
		}
	})

	t.Run("selects the commit target", func(t *testing.T) {
		target, err := ReviewTargetFromOptions(ReviewTargetOptions{Commit: "abc123"})
		if err != nil {
			t.Fatal(err)
		}
		if target.Kind != ReviewTargetCommit || target.Ref != "abc123" {
			t.Fatalf("target = %#v", target)
		}
	})

	t.Run("selects the range target", func(t *testing.T) {
		target, err := ReviewTargetFromOptions(ReviewTargetOptions{Range: "main...HEAD"})
		if err != nil {
			t.Fatal(err)
		}
		if target.Kind != ReviewTargetRange || target.Spec != "main...HEAD" {
			t.Fatalf("target = %#v", target)
		}
	})

	t.Run("refuses two targets at once", func(t *testing.T) {
		cases := []struct {
			options ReviewTargetOptions
			want    string
		}{
			{ReviewTargetOptions{Base: "main", Uncommitted: true}, "--base and --uncommitted cannot be combined"},
			{ReviewTargetOptions{Base: "main", Commit: "abc"}, "--base and --commit cannot be combined"},
			{ReviewTargetOptions{Uncommitted: true, Commit: "abc"}, "--uncommitted and --commit cannot be combined"},
			{ReviewTargetOptions{Base: "main", Range: "a..b"}, "--base and --range cannot be combined"},
			{ReviewTargetOptions{Commit: "abc", Range: "a..b"}, "--commit and --range cannot be combined"},
		}
		for _, tc := range cases {
			_, err := ReviewTargetFromOptions(tc.options)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("options %#v: err = %v, want %q", tc.options, err, tc.want)
			}
		}
	})
}
