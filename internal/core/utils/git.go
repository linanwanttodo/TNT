// git 仓库信息工具：远端 URL、当前分支（带短时缓存）、worktree 列表与 diff 快照。
//
// 来源：core/utils/git.ts
package utils

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const branchCacheTTLMs = 5000

func runGitCommand(cwd string, args ...string) (string, int, error) {
	cmd := exec.Command("git", args...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}
	return stdout.String(), exitCode, err
}

func processCwd() string {
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return "."
}

// GetGitRemoteURL 返回当前仓库指定 remote 的 URL；默认为 "origin"。
// 找不到或命令失败时返回 nil。
func GetGitRemoteURL(remote ...string) *string {
	name := "origin"
	if len(remote) > 0 && remote[0] != "" {
		name = remote[0]
	}
	out, _, err := runGitCommand(processCwd(), "remote", "get-url", name)
	if err != nil {
		return nil
	}
	trimmed := strings.TrimSpace(out)
	return &trimmed
}

var (
	branchCacheMu sync.Mutex
	branchCache   *struct {
		cwd    string
		branch *string
		at     int64
	}
)

// GetGitBranch 返回当前 git 分支名，失败或非仓库时返回 nil。
// 状态栏每个流式分片都会重渲染，而该查询同步 spawn git；缓存几秒可把
// 长回答的数百次 spawn 降到几次，同时仍能在切分支后很快反映出来。
func GetGitBranch(now ...int64) *string {
	timestamp := time.Now().UnixMilli()
	if len(now) > 0 {
		timestamp = now[0]
	}
	cwd := processCwd()

	branchCacheMu.Lock()
	if branchCache != nil && branchCache.cwd == cwd && timestamp-branchCache.at < branchCacheTTLMs {
		cached := branchCache.branch
		branchCacheMu.Unlock()
		return copyStringPtr(cached)
	}
	branchCacheMu.Unlock()

	var branch *string
	if out, _, err := runGitCommand(cwd, "branch", "--show-current"); err == nil {
		if trimmed := strings.TrimSpace(out); trimmed != "" {
			branch = &trimmed
		}
	}

	branchCacheMu.Lock()
	branchCache = &struct {
		cwd    string
		branch *string
		at     int64
	}{cwd: cwd, branch: copyStringPtr(branch), at: timestamp}
	branchCacheMu.Unlock()
	return copyStringPtr(branch)
}

func copyStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

// ResetGitBranchCache 丢弃缓存的分支名，下次调用重新询问 git。
func ResetGitBranchCache() {
	branchCacheMu.Lock()
	branchCache = nil
	branchCacheMu.Unlock()
}

// IsGitRepo 判断目录是否位于 git 仓库内；cwd 为空时使用进程 cwd。
func IsGitRepo(cwd ...string) bool {
	dir := processCwd()
	if len(cwd) > 0 && cwd[0] != "" {
		dir = cwd[0]
	}
	_, _, err := runGitCommand(dir, "rev-parse", "--is-inside-work-tree")
	return err == nil
}

// WorktreeInfo 是 `git worktree list` 中的一项。
type WorktreeInfo struct {
	Path     string  `json:"path"`
	Branch   *string `json:"branch"`
	Head     string  `json:"head"`
	Detached bool    `json:"detached"`
	Bare     bool    `json:"bare"`
}

// ListWorktrees 返回目录所属仓库的每个 checkout；非仓库时返回空切片。
func ListWorktrees(cwd ...string) []WorktreeInfo {
	dir := processCwd()
	if len(cwd) > 0 && cwd[0] != "" {
		dir = cwd[0]
	}
	raw, _, err := runGitCommand(dir, "worktree", "list", "--porcelain")
	if err != nil {
		return []WorktreeInfo{}
	}
	worktrees := []WorktreeInfo{}
	hasCurrent := false
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "worktree ") {
			// git 用正斜杠和自选的 8.3 短名拼路径，canonicalPath 统一拼法。
			worktrees = append(worktrees, WorktreeInfo{
				Path: util.CanonicalPath(strings.TrimSpace(strings.TrimPrefix(line, "worktree "))),
			})
			hasCurrent = true
			continue
		}
		if !hasCurrent {
			continue
		}
		current := &worktrees[len(worktrees)-1]
		switch {
		case line == "detached":
			current.Detached = true
		case line == "bare":
			current.Bare = true
		case strings.HasPrefix(line, "HEAD "):
			current.Head = strings.TrimSpace(strings.TrimPrefix(line, "HEAD "))
		case strings.HasPrefix(line, "branch "):
			branch := strings.TrimSpace(strings.TrimPrefix(line, "branch "))
			branch = strings.TrimPrefix(branch, "refs/heads/")
			current.Branch = &branch
		}
	}
	result := make([]WorktreeInfo, 0, len(worktrees))
	for _, worktree := range worktrees {
		if !worktree.Bare {
			result = append(result, worktree)
		}
	}
	return result
}

// IsGitHubActions 判断是否在 GitHub Actions 中运行。
func IsGitHubActions() bool {
	return os.Getenv("GITHUB_ACTIONS") == "true"
}

// IsRemoteAgent 判断远端 agent runner 是否设置了环境标记。
func IsRemoteAgent() bool {
	return os.Getenv("TNT_REMOTE") == "true"
}

// GetGitHubActionsRepoURL 从 GitHub Actions 环境变量读取仓库 URL；不可用时返回 nil。
func GetGitHubActionsRepoURL() *string {
	if !IsGitHubActions() {
		return nil
	}
	repo := os.Getenv("GITHUB_REPOSITORY")
	if repo == "" {
		return nil
	}
	serverURL := os.Getenv("GITHUB_SERVER_URL")
	if serverURL == "" {
		serverURL = "https://github.com"
	}
	url := serverURL + "/" + repo
	return &url
}

// GetRepoURL 按优先级返回仓库 URL：GitHub Actions 环境变量、git 远端 URL、
// 当前工作目录（兜底）。
func GetRepoURL() string {
	if actionsURL := GetGitHubActionsRepoURL(); actionsURL != nil {
		return *actionsURL
	}
	cwd := processCwd()
	if !IsGitRepo(cwd) {
		return cwd
	}
	url := cwd
	if remote := GetGitRemoteURL(); remote != nil && *remote != "" {
		url = *remote
	}
	if strings.HasSuffix(url, ".git") {
		return strings.TrimSuffix(url, ".git")
	}
	return url
}

// GitDiffSnapshot 是工作区相对 main 的 diff 快照。
type GitDiffSnapshot struct {
	Diff      string `json:"diff"`
	RepoFound bool   `json:"repoFound"`
}

// GetGitDiffSnapshot 取当前仓库相对 main 的 diff；不在仓库中时 repoFound=false。
func GetGitDiffSnapshot(ctx context.Context) (GitDiffSnapshot, error) {
	run := func(args ...string) (string, int, error) {
		cmd := exec.CommandContext(ctx, "git", args...)
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		err := cmd.Run()
		code := 0
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				code = exitErr.ExitCode()
			} else {
				return "", -1, err
			}
		}
		return stdout.String(), code, err
	}

	if _, code, err := run("rev-parse", "--git-dir"); err != nil {
		if code == 128 {
			return GitDiffSnapshot{Diff: "", RepoFound: false}, nil
		}
		return GitDiffSnapshot{}, err
	}
	out, code, err := run("diff", "main")
	if err != nil {
		if code == 1 && out != "" {
			return GitDiffSnapshot{Diff: out, RepoFound: true}, nil
		}
		if code == 128 {
			return GitDiffSnapshot{Diff: "", RepoFound: false}, nil
		}
		return GitDiffSnapshot{}, err
	}
	return GitDiffSnapshot{Diff: out, RepoFound: true}, nil
}
