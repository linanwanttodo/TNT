// 评审目标与 diff 上下文：把 --base/--uncommitted/--commit/--range 解析成
// 互斥的 ReviewTarget，并调用 git 收集 patch、变更文件与 stat（含未跟踪文件）。
//
// 来源：extensions/cli/src/commands/review/diffContext.ts
package review

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"unicode/utf16"

	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

func readFileString(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// MaxDiffSize 是传给评审代理的 diff 上限（50KB）。
const MaxDiffSize = 50 * 1024

// maxUntrackedFileSize 是单个未跟踪文件的展示上限（20KB）。
const maxUntrackedFileSize = 20 * 1024

// DiffContext 是评审所针对的 diff 信息。
type DiffContext struct {
	BaseBranch   string   `json:"baseBranch"`
	Diff         string   `json:"diff"`
	ChangedFiles []string `json:"changedFiles"`
	Stat         string   `json:"stat"`
	Truncated    bool     `json:"truncated"`
}

// ReviewTargetKind 是目标类型。
type ReviewTargetKind string

const (
	ReviewTargetBase        ReviewTargetKind = "base"
	ReviewTargetUncommitted ReviewTargetKind = "uncommitted"
	ReviewTargetCommit      ReviewTargetKind = "commit"
	ReviewTargetRange       ReviewTargetKind = "range"
)

// ReviewTarget 描述要评审的 diff 形态。
type ReviewTarget struct {
	Kind ReviewTargetKind `json:"kind"`
	Base string           `json:"base,omitempty"`
	Ref  string           `json:"ref,omitempty"`
	Spec string           `json:"spec,omitempty"`
}

// ReviewTargetOptions 是 CLI 上互斥的目标 flag。
type ReviewTargetOptions struct {
	Base        string
	Uncommitted bool
	Commit      string
	Range       string
}

// ReviewTargetFromOptions 把 CLI flag 解析成唯一目标；同时给出多个会报错。
func ReviewTargetFromOptions(options ReviewTargetOptions) (ReviewTarget, error) {
	chosen := make([]string, 0, 4)
	if options.Base != "" {
		chosen = append(chosen, "--base")
	}
	if options.Uncommitted {
		chosen = append(chosen, "--uncommitted")
	}
	if options.Commit != "" {
		chosen = append(chosen, "--commit")
	}
	if options.Range != "" {
		chosen = append(chosen, "--range")
	}
	if len(chosen) > 1 {
		return ReviewTarget{}, fmt.Errorf("%s cannot be combined", strings.Join(chosen, " and "))
	}

	if options.Commit != "" {
		return ReviewTarget{Kind: ReviewTargetCommit, Ref: options.Commit}, nil
	}
	if options.Range != "" {
		return ReviewTarget{Kind: ReviewTargetRange, Spec: options.Range}, nil
	}
	if options.Uncommitted {
		return ReviewTarget{Kind: ReviewTargetUncommitted}, nil
	}
	return ReviewTarget{Kind: ReviewTargetBase, Base: options.Base}, nil
}

// WorktreeTargetOptions 是建工作树时的 ref/工作区开关。
type WorktreeTargetOptions struct {
	Ref                *string
	IncludeWorkingTree *bool
}

// WorktreeOptionsForTarget 决定某目标需要的工作树：commit 固定在提交上且不复制工作区。
func WorktreeOptionsForTarget(target ReviewTarget) WorktreeTargetOptions {
	if target.Kind == ReviewTargetCommit {
		ref := target.Ref
		include := false
		return WorktreeTargetOptions{Ref: &ref, IncludeWorkingTree: &include}
	}
	return WorktreeTargetOptions{}
}

// execOptions 是 execFileSync 的调用选项。
type execOptions struct {
	Dir       string
	Input     *string
	MaxBuffer int
}

// execFileSync 是 child_process.execFileSync 的 Go 替身，返回 stdout、stderr 与错误；
// 测试可替换它以注入假的命令输出。
var execFileSync = execFileSyncDefault

func execFileSyncDefault(name string, args []string, opts execOptions) (string, string, error) {
	cmd := exec.Command(name, args...)
	if opts.Dir != "" {
		cmd.Dir = opts.Dir
	}
	if opts.Input != nil {
		cmd.Stdin = strings.NewReader(*opts.Input)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

// jsLength 返回 JS 字符串长度（UTF-16 码元数）。
func jsLength(text string) int {
	units := 0
	for _, r := range text {
		if r >= 0x10000 {
			units += 2
		} else {
			units++
		}
	}
	return units
}

// jsSlice 按 JS String.slice 的 UTF-16 码元语义截取。
func jsSlice(text string, maxUnits int) string {
	if maxUnits <= 0 {
		return ""
	}
	encoded := utf16.Encode([]rune(text))
	if len(encoded) <= maxUnits {
		return text
	}
	return string(utf16.Decode(encoded[:maxUnits]))
}

func detectDefaultBranch() string {
	if stdout, _, err := execFileSync("git", []string{"symbolic-ref", "refs/remotes/origin/HEAD"}, execOptions{}); err == nil {
		ref := strings.TrimSpace(stdout)
		return strings.Replace(ref, "refs/remotes/origin/", "", 1)
	}
	if _, _, err := execFileSync("git", []string{"rev-parse", "--verify", "main"}, execOptions{}); err == nil {
		return "main"
	}
	if _, _, err := execFileSync("git", []string{"rev-parse", "--verify", "master"}, execOptions{}); err == nil {
		return "master"
	}
	return "main"
}

// gitPlainPaths 让 git 列表里的非 ASCII 路径保持原样，否则中文文件名无法再打开。
var gitPlainPaths = []string{"-c", "core.quotepath=off"}

type untrackedCollection struct {
	paths []string
	patch string
}

func collectUntracked() untrackedCollection {
	args := append(append([]string{}, gitPlainPaths...), "ls-files", "--others", "--exclude-standard")
	listed, _, err := execFileSync("git", args, execOptions{MaxBuffer: 10 * 1024 * 1024})
	if err != nil {
		return untrackedCollection{}
	}
	listed = strings.TrimSpace(listed)
	paths := []string{}
	if listed != "" {
		paths = strings.Split(listed, "\n")
	}
	blocks := make([]string, 0, len(paths))
	for _, file := range paths {
		content, err := readFileString(file)
		if err != nil {
			blocks = append(blocks, fmt.Sprintf("--- /dev/null\n+++ b/%s\n(could not be read)\n", file))
			continue
		}
		if strings.ContainsRune(content, 0) {
			blocks = append(blocks, fmt.Sprintf("--- /dev/null\n+++ b/%s\n(binary file, not shown)\n", file))
			continue
		}
		text := content
		cut := jsLength(text) > maxUntrackedFileSize
		shown := text
		if cut {
			shown = jsSlice(text, maxUntrackedFileSize)
		}
		lines := strings.Split(shown, "\n")
		plusLines := make([]string, 0, len(lines))
		for _, line := range lines {
			plusLines = append(plusLines, "+"+line)
		}
		block := fmt.Sprintf("--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", file, len(lines)) +
			strings.Join(plusLines, "\n") + "\n"
		if cut {
			block += "+(stopped: the file is larger than the review limit)\n"
		}
		blocks = append(blocks, block)
	}
	return untrackedCollection{paths: paths, patch: strings.Join(blocks, "")}
}

type collectedDiff struct {
	diff         string
	changedFiles []string
	stat         string
	truncated    bool
}

func collectDiff(gitForm, nameForm, statForm []string, includeUntracked bool) collectedDiff {
	diff, _, err := execFileSync("git", gitForm, execOptions{MaxBuffer: 10 * 1024 * 1024})
	if err != nil {
		diff = ""
	}

	var untracked *untrackedCollection
	if includeUntracked {
		collected := collectUntracked()
		untracked = &collected
		if collected.patch != "" {
			diff = diff + collected.patch
		}
	}

	truncated := false
	if jsLength(diff) > MaxDiffSize {
		diff = jsSlice(diff, MaxDiffSize)
		truncated = true
	}

	changedFiles := []string{}
	nameArgs := append(append([]string{}, gitPlainPaths...), nameForm...)
	if fileList, _, err := execFileSync("git", nameArgs, execOptions{}); err == nil {
		fileList = strings.TrimSpace(fileList)
		if fileList != "" {
			changedFiles = strings.Split(fileList, "\n")
		}
	}
	if untracked != nil {
		changedFiles = append(changedFiles, untracked.paths...)
	}

	stat := ""
	if statOut, _, err := execFileSync("git", statForm, execOptions{}); err == nil {
		stat = strings.TrimSpace(statOut)
	}
	if untracked != nil && len(untracked.paths) > 0 {
		parts := make([]string, 0, 2)
		if stat != "" {
			parts = append(parts, stat)
		}
		parts = append(parts, fmt.Sprintf("%d untracked (not counted in the numbers above)", len(untracked.paths)))
		stat = strings.Join(parts, "\n")
	}

	return collectedDiff{diff: diff, changedFiles: changedFiles, stat: stat, truncated: truncated}
}

func collectDiffAgainst(againstRef string, includeUntracked bool) collectedDiff {
	return collectDiff(
		[]string{"diff", againstRef},
		[]string{"diff", "--name-only", againstRef},
		[]string{"diff", "--stat", againstRef},
		includeUntracked,
	)
}

func diffContextFrom(baseBranch string, collected collectedDiff) DiffContext {
	return DiffContext{
		BaseBranch:   baseBranch,
		Diff:         collected.diff,
		ChangedFiles: collected.changedFiles,
		Stat:         collected.stat,
		Truncated:    collected.truncated,
	}
}

// ComputeDiffContext 计算评审所针对的 diff；零值目标按 base 处理。
func ComputeDiffContext(target ReviewTarget) DiffContext {
	if target.Kind == "" {
		target.Kind = ReviewTargetBase
	}
	if target.Kind == ReviewTargetUncommitted {
		return diffContextFrom("HEAD", collectDiffAgainst("HEAD", true))
	}

	if target.Kind == ReviewTargetCommit {
		// show 覆盖 diff <ref>^ <ref> 覆盖不到的无父提交（root commit）。
		return diffContextFrom(target.Ref, collectDiff(
			[]string{"show", "--format=", target.Ref},
			[]string{"show", "--format=", "--name-only", target.Ref},
			[]string{"show", "--format=", "--stat", target.Ref},
			false,
		))
	}

	if target.Kind == ReviewTargetRange {
		return diffContextFrom(target.Spec, collectDiffAgainst(target.Spec, false))
	}

	base := target.Base
	if base == "" {
		base = detectDefaultBranch()
	}

	mergeBase := ""
	if stdout, _, err := execFileSync("git", []string{"merge-base", base, "HEAD"}, execOptions{}); err == nil {
		mergeBase = strings.TrimSpace(stdout)
	} else {
		coreutil.SessionLog.Warn(fmt.Sprintf("Could not find merge-base with %s, falling back to direct diff", base), nil)
		mergeBase = base
	}

	return diffContextFrom(base, collectDiffAgainst(mergeBase, true))
}
