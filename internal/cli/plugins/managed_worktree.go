// 受管 worktree：为会话创建一个独立的 git worktree 目录，作为该会话的 cwd，
// 让编辑与提交不碰主检出目录。
//
// 来源：extensions/cli/src/plugins/managedWorktree.ts
package plugins

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ManagedWorktreeInfo 是一个受管 worktree 的摘要。
type ManagedWorktreeInfo struct {
	// WorktreePath 是 worktree 目录，也是会话 cwd。
	WorktreePath string `json:"worktreePath"`
	// Label 是给界面用的短标签 "<repoName> · <bucket>"。
	Label string `json:"label"`
	// Branch 是创建 worktree 的起始分支；没有时为 detached。
	Branch string `json:"branch,omitempty"`
}

// ManagedWorktreeError 是受管 worktree 的错误，带稳定的 code 与细节。
type ManagedWorktreeError struct {
	Message string
	Code    string
	Detail  string
}

func (e *ManagedWorktreeError) Error() string { return e.Message }

func newWorktreeError(message, code, detail string) *ManagedWorktreeError {
	return &ManagedWorktreeError{Message: message, Code: code, Detail: detail}
}

// managedRoot 返回固定的受管根目录：<data root>/worktrees。
func managedRoot() string {
	return filepath.Join(util.GlobalDir(""), "worktrees")
}

// gitContext 是一个工作区对应的 git 仓库上下文。
type gitContext struct {
	// Toplevel 是仓库顶层（worktree 永远检出整个仓库）。
	Toplevel string
	RepoName string
	// Subdirectory 是项目目录相对顶层的位置；在根目录时为空。
	Subdirectory string
}

func runGit(cwd string, args []string, timeout time.Duration) (string, string, error) {
	var ctx context.Context
	var cancel context.CancelFunc
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), timeout)
		defer cancel()
	} else {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = cwd
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func git(cwd string, args []string) (string, string, error) {
	stdout, stderr, err := runGit(cwd, args, 120*time.Second)
	if err != nil {
		detail := err.Error()
		if trimmed := strings.TrimSpace(stderr); trimmed != "" {
			detail += ": " + trimmed
		}
		return "", "", newWorktreeError(fmt.Sprintf("git %s failed", args[0]), "git-failed", detail)
	}
	return stdout, stderr, nil
}

func resolveGitContext(workspacePath string) (gitContext, error) {
	toplevelRaw, _, err := git(workspacePath, []string{"rev-parse", "--show-toplevel"})
	if err != nil {
		return gitContext{}, err
	}
	toplevel := strings.TrimSpace(toplevelRaw)
	if toplevel == "" {
		return gitContext{}, newWorktreeError("not a git repository", "not-a-repository", workspacePath)
	}
	absWorkspace, err := filepath.Abs(workspacePath)
	if err != nil {
		absWorkspace = workspacePath
	}
	relative, err := filepath.Rel(toplevel, absWorkspace)
	if err != nil {
		relative = ""
	}
	subdirectory := ""
	if relative != "" && !strings.HasPrefix(relative, "..") {
		subdirectory = relative
	}
	return gitContext{
		Toplevel:     toplevel,
		RepoName:     filepath.Base(toplevel),
		Subdirectory: subdirectory,
	}, nil
}

// taskCwd 保持项目目录在 worktree 内的相对位置（单仓库根目录场景）。
func taskCwd(worktreeRoot string, context gitContext) (string, error) {
	if context.Subdirectory == "" {
		return worktreeRoot, nil
	}
	joined := filepath.Join(worktreeRoot, context.Subdirectory)
	if _, err := os.Stat(joined); err != nil {
		return "", newWorktreeError(
			"the project directory does not exist in the worktree",
			"start-ref-missing-subdir",
			context.Subdirectory,
		)
	}
	return joined, nil
}

func bucket() string {
	// 4 位十六进制保持 Windows 路径短；碰撞窗口很小，重试 mkdir 会重新掷。
	raw := make([]byte, 2)
	if _, err := rand.Read(raw); err != nil {
		return "0000"
	}
	return hex.EncodeToString(raw)
}

// copyIgnoredFiles 复制仓库通过 .worktreeinclude 声明的被忽略文件（例如 .env）。
// 没有该文件时不复制任何东西。
func copyIgnoredFiles(context gitContext, worktreeRoot string) (int, error) {
	includePath := filepath.Join(context.Toplevel, ".worktreeinclude")
	if _, err := os.Stat(includePath); err != nil {
		return 0, nil
	}
	listing, _, err := runGit(context.Toplevel, []string{
		"ls-files",
		"--others",
		"--ignored",
		"--exclude-from=.worktreeinclude",
		"--exclude-standard",
	}, 0)
	if err != nil {
		return 0, newWorktreeError(
			"could not list .worktreeinclude files",
			"git-failed",
			err.Error(),
		)
	}
	root := filepath.Clean(worktreeRoot)
	copied := 0
	for _, line := range strings.Split(listing, "\n") {
		relative := strings.TrimSpace(line)
		if relative == "" {
			continue
		}
		relative = filepath.FromSlash(relative)
		source := filepath.Join(context.Toplevel, relative)
		target := filepath.Join(root, relative)
		stat, err := os.Lstat(source)
		if err != nil {
			continue
		}
		if !stat.Mode().IsRegular() {
			continue
		}
		// 父目录是符号链接会让复制逃出 worktree；这是硬停机而不是跳过。
		parent := filepath.Clean(filepath.Dir(target))
		insideWorktree := false
		for probe := parent; ; {
			if probe == root {
				insideWorktree = true
				break
			}
			next := filepath.Dir(probe)
			if next == probe {
				break
			}
			probe = next
		}
		if !insideWorktree {
			return 0, newWorktreeError(
				"a .worktreeinclude target resolves outside the worktree",
				"copy-failed",
				relative,
			)
		}
		if parentStat, err := os.Lstat(parent); err == nil && parentStat.Mode()&os.ModeSymlink != 0 {
			return 0, newWorktreeError(
				"a .worktreeinclude target parent is a symlink",
				"copy-failed",
				relative,
			)
		}
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return 0, err
		}
		if _, err := os.Stat(target); err == nil {
			continue
		}
		content, err := os.ReadFile(source)
		if err != nil {
			return 0, err
		}
		mode := stat.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		if err := os.WriteFile(target, content, mode); err != nil {
			return 0, err
		}
		copied++
	}
	return copied, nil
}

// CreateManagedWorktreeOptions 是 CreateManagedWorktree 的选项。
type CreateManagedWorktreeOptions struct {
	WorkspacePath string
	// Ref 是分支、tag 或 sha；为空表示当前 HEAD（detached）。
	Ref string
}

// CreateManagedWorktree 从分支、tag 或 HEAD 创建一个受管 worktree。
func CreateManagedWorktree(options CreateManagedWorktreeOptions) (ManagedWorktreeInfo, error) {
	// ref 来自 `/worktree create` 参数，绝不能被当作选项：以 "-" 开头的
	// ref 放到 `worktree add` 命令行后会被 git 解析成选项（argv 注入）。
	if options.Ref != "" && strings.HasPrefix(options.Ref, "-") {
		return ManagedWorktreeInfo{}, newWorktreeError(
			"a worktree ref must not start with '-'",
			"invalid-ref",
			options.Ref,
		)
	}
	context, err := resolveGitContext(options.WorkspacePath)
	if err != nil {
		return ManagedWorktreeInfo{}, err
	}
	root := managedRoot()
	if err := os.MkdirAll(root, 0o755); err != nil {
		return ManagedWorktreeInfo{}, err
	}

	worktreeRoot := ""
	var lastError error
	for attempt := 0; attempt < 5; attempt++ {
		candidate := filepath.Join(root, bucket(), context.RepoName)
		if err := os.MkdirAll(filepath.Dir(candidate), 0o755); err != nil {
			return ManagedWorktreeInfo{}, err
		}
		args := []string{"worktree", "add"}
		if options.Ref != "" {
			args = append(args, candidate, options.Ref)
		} else {
			args = append(args, "--detach", candidate)
		}
		if _, _, err := git(context.Toplevel, args); err != nil {
			lastError = err
			// 只有目录确实存在时才可能是 bucket 碰撞；真正的 git 失败（坏 ref）必须立刻抛出。
			if _, statErr := os.Stat(candidate); statErr != nil {
				return ManagedWorktreeInfo{}, err
			}
			continue
		}
		worktreeRoot = candidate
		break
	}
	if worktreeRoot == "" {
		if lastError != nil {
			return ManagedWorktreeInfo{}, lastError
		}
		return ManagedWorktreeInfo{}, newWorktreeError("worktree add failed", "git-failed", "")
	}

	taskCwdPath, err := taskCwd(worktreeRoot, context)
	if err != nil {
		cleanupWorktree(context.Toplevel, worktreeRoot)
		return ManagedWorktreeInfo{}, err
	}
	copied, err := copyIgnoredFiles(context, worktreeRoot)
	if err != nil {
		// worktree 已经登记在源仓库里；任务 cwd 或复制失败必须把它回收，
		// 否则这个孤儿在界面里删不掉。
		cleanupWorktree(context.Toplevel, worktreeRoot)
		return ManagedWorktreeInfo{}, err
	}
	ref := options.Ref
	if ref == "" {
		ref = "HEAD"
	}
	util.SessionLog.Info("Managed worktree created", map[string]any{
		"worktreePath":       taskCwdPath,
		"ref":                ref,
		"copiedIgnoredFiles": copied,
	})

	branch := ""
	if options.Ref != "" {
		branch = options.Ref
	} else if stdout, _, err := git(taskCwdPath, []string{"rev-parse", "--abbrev-ref", "HEAD"}); err == nil {
		name := strings.TrimSpace(stdout)
		if name != "HEAD" {
			branch = name
		}
	}

	return ManagedWorktreeInfo{
		WorktreePath: taskCwdPath,
		Label:        context.RepoName + " · " + filepath.Base(filepath.Dir(worktreeRoot)),
		Branch:       branch,
	}, nil
}

func cleanupWorktree(toplevel, worktreeRoot string) {
	_, _, _ = git(toplevel, []string{"worktree", "remove", "--force", worktreeRoot})
	_, _, _ = git(toplevel, []string{"worktree", "prune"})
}

// ManagedWorktreeRoot 返回 CLI 拥有的受管根目录；worktree 位于其下才属于 TNT。
func ManagedWorktreeRoot() string {
	return managedRoot()
}

func isManagedPath(candidate string) bool {
	root := managedRoot()
	absCandidate, err := filepath.Abs(candidate)
	if err != nil {
		absCandidate = candidate
	}
	relative, err := filepath.Rel(root, absCandidate)
	if err != nil {
		return false
	}
	// 受管布局是 <bucket>/<repoName>：根下恰好两段。
	return !strings.HasPrefix(relative, "..") && len(strings.Split(relative, string(os.PathSeparator))) == 2
}

type worktreeListEntry struct {
	WorktreePath string
	Head         string
	Branch       string
	Detached     bool
}

func listWorktrees(sourceRepo string) ([]worktreeListEntry, error) {
	stdout, _, err := git(sourceRepo, []string{"worktree", "list", "--porcelain"})
	if err != nil {
		return nil, err
	}
	entries := make([]worktreeListEntry, 0)
	var current *worktreeListEntry
	for _, line := range strings.Split(stdout, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			if current != nil {
				entries = append(entries, *current)
			}
			current = &worktreeListEntry{WorktreePath: strings.TrimPrefix(line, "worktree ")}
		case current != nil && strings.HasPrefix(line, "HEAD "):
			current.Head = strings.TrimPrefix(line, "HEAD ")
		case current != nil && strings.HasPrefix(line, "branch "):
			current.Branch = strings.Replace(strings.TrimPrefix(line, "branch "), "refs/heads/", "", 1)
		case current != nil && line == "detached":
			current.Detached = true
		}
	}
	if current != nil {
		entries = append(entries, *current)
	}
	return entries, nil
}

// ManagedWorktreeListItem 是列表里的一个受管 worktree。
type ManagedWorktreeListItem struct {
	ManagedWorktreeInfo
	Dirty          bool   `json:"dirty"`
	Head           string `json:"head,omitempty"`
	UsedBySessions int    `json:"usedBySessions"`
}

// ListManagedWorktreesOptions 是 ListManagedWorktrees 的选项。
type ListManagedWorktreesOptions struct {
	WorkspacePath string
}

// ListManagedWorktrees 列出一个源仓库的受管 worktree，按目录名排序。
func ListManagedWorktrees(options ListManagedWorktreesOptions) ([]ManagedWorktreeListItem, error) {
	context, err := resolveGitContext(options.WorkspacePath)
	if err != nil {
		return nil, err
	}
	entries, err := listWorktrees(context.Toplevel)
	if err != nil {
		return nil, err
	}
	result := make([]ManagedWorktreeListItem, 0)
	for _, entry := range entries {
		if !isManagedPath(entry.WorktreePath) {
			continue
		}
		dirty := false
		if stdout, _, err := git(entry.WorktreePath, []string{"status", "--porcelain"}); err == nil {
			dirty = strings.TrimSpace(stdout) != ""
		}
		head := ""
		if entry.Head != "" {
			head = entry.Head
			if len(head) > 7 {
				head = head[:7]
			}
		}
		result = append(result, ManagedWorktreeListItem{
			ManagedWorktreeInfo: ManagedWorktreeInfo{
				WorktreePath: entry.WorktreePath,
				Label:        context.RepoName + " · " + filepath.Base(filepath.Dir(entry.WorktreePath)),
				Branch:       entry.Branch,
			},
			Dirty:          dirty,
			Head:           head,
			UsedBySessions: countSessionsUnder(entry.WorktreePath),
		})
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].WorktreePath < result[j].WorktreePath
	})
	return result, nil
}

func countSessionsUnder(worktreePath string) int {
	absWorktree, err := filepath.Abs(worktreePath)
	if err != nil {
		absWorktree = worktreePath
	}
	target := strings.ToLower(absWorktree)
	count := 0
	for _, meta := range session.SessionStoreSingleton.List(session.SessionStoreListOptions{
		IncludeSubagents: true,
		Limit:            500,
	}) {
		if meta.WorkspaceDirectory == "" {
			continue
		}
		absDir, err := filepath.Abs(meta.WorkspaceDirectory)
		if err != nil {
			absDir = meta.WorkspaceDirectory
		}
		if strings.ToLower(absDir) == target {
			count++
		}
	}
	return count
}

// RemoveManagedWorktreeOptions 是 RemoveManagedWorktree 的选项。
type RemoveManagedWorktreeOptions struct {
	WorkspacePath string
	WorktreePath  string
	Force         bool
}

// RemoveManagedWorktree 删除一个受管 worktree。
// 有活跃会话（或有未提交改动且未强制）时拒绝：数据只在这个目录里。
func RemoveManagedWorktree(options RemoveManagedWorktreeOptions) error {
	context, err := resolveGitContext(options.WorkspacePath)
	if err != nil {
		return err
	}
	if !isManagedPath(options.WorktreePath) {
		return newWorktreeError(
			"not a TNT-managed worktree",
			"not-a-repository",
			options.WorktreePath,
		)
	}
	used := countSessionsUnder(options.WorktreePath)
	if used > 0 && !options.Force {
		return newWorktreeError(
			fmt.Sprintf("%d session(s) still use this worktree", used),
			"git-failed",
			options.WorktreePath,
		)
	}
	args := []string{"worktree", "remove"}
	if options.Force {
		args = append(args, "--force")
	}
	args = append(args, options.WorktreePath)
	if _, _, err := git(context.Toplevel, args); err != nil {
		return err
	}
	_, _, _ = git(context.Toplevel, []string{"worktree", "prune"})
	return nil
}

// ManagedWorktreeAvailable 报告输入栏是否可提供 worktree 勾选项。
func ManagedWorktreeAvailable(workspacePath string) bool {
	_, err := resolveGitContext(workspacePath)
	return err == nil
}

// ManagedWorktreeHead 是起始引用里的当前 HEAD。
type ManagedWorktreeHead struct {
	Sha string `json:"sha"`
	// BranchName 在 detached HEAD 时为 null。
	BranchName *string `json:"branchName"`
}

// ManagedWorktreeStartRefs 是 worktree 分支选择器的起始引用候选。
type ManagedWorktreeStartRefs struct {
	// Head 是当前 HEAD；没有提交时为 null。
	Head          *ManagedWorktreeHead `json:"head"`
	LocalBranches []string             `json:"localBranches"`
	// RemoteBranches 是 "origin/main" 形状；符号引用 "<remote>/HEAD" 被排除。
	RemoteBranches []string `json:"remoteBranches"`
}

// ListStartRefsOptions 是 ListStartRefs 的选项。
type ListStartRefsOptions struct {
	WorkspacePath string
}

// ListStartRefs 返回当前 HEAD、本地分支和远程跟踪引用（不执行 fetch）。
func ListStartRefs(options ListStartRefsOptions) (*ManagedWorktreeStartRefs, error) {
	context, err := resolveGitContext(options.WorkspacePath)
	if err != nil {
		return nil, err
	}
	var head *ManagedWorktreeHead
	localBranches := make([]string, 0)
	remoteBranches := make([]string, 0)

	if headRaw, _, err := git(context.Toplevel, []string{"rev-parse", "HEAD"}); err == nil {
		sha := strings.TrimSpace(headRaw)
		if sha != "" {
			var branchName *string
			if branchRaw, _, err := git(context.Toplevel, []string{"rev-parse", "--abbrev-ref", "HEAD"}); err == nil {
				name := strings.TrimSpace(branchRaw)
				if name != "HEAD" {
					branchName = &name
				}
			}
			head = &ManagedWorktreeHead{Sha: sha, BranchName: branchName}
		}
	}

	if localRaw, _, err := git(context.Toplevel, []string{"branch", "--format=%(refname:short)"}); err == nil {
		for _, line := range strings.Split(localRaw, "\n") {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				localBranches = append(localBranches, trimmed)
			}
		}
	}

	if remoteRaw, _, err := git(context.Toplevel, []string{"branch", "--remotes", "--format=%(refname:short)"}); err == nil {
		for _, line := range strings.Split(remoteRaw, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" && !strings.HasSuffix(trimmed, "/HEAD") {
				remoteBranches = append(remoteBranches, trimmed)
			}
		}
	}

	return &ManagedWorktreeStartRefs{
		Head:           head,
		LocalBranches:  localBranches,
		RemoteBranches: remoteBranches,
	}, nil
}
