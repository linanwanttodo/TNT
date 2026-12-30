// 会议房间的按成员 git worktree 隔离。
// 每个写入成员在基于宿主 HEAD 的独立分支上有自己的检出；取回工作是宿主确认的两步操作：
// planMerge 只读地展示 diff 与冲突，applyMerge 没有显式确认、宿主树脏或有冲突时拒绝。
// 来源：core/meeting/node/worktree.ts
package node

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// MemberWorktree 是一个成员的隔离检出。
type MemberWorktree struct {
	MemberID   string `json:"memberId"`
	Path       string `json:"path"`
	Branch     string `json:"branch"`
	BaseCommit string `json:"baseCommit"`
}

// MergePlan 是合并预览。
type MergePlan struct {
	MemberID     string   `json:"memberId"`
	Branch       string   `json:"branch"`
	ChangedFiles []string `json:"changedFiles"`
	DiffStat     string   `json:"diffStat"`
	Conflicts    []string `json:"conflicts"`
	Empty        bool     `json:"empty"`
}

type gitResult struct {
	stdout string
	stderr string
	code   int
}

func gitAllowFail(ctx context.Context, cwd string, args ...string) gitResult {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = cwd
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		code = 1
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		}
	}
	return gitResult{stdout: stdout.String(), stderr: stderr.String(), code: code}
}

func gitStrict(ctx context.Context, cwd string, args ...string) (string, string, error) {
	result := gitAllowFail(ctx, cwd, args...)
	if result.code != 0 {
		return result.stdout, result.stderr, fmt.Errorf("git %s failed with exit code %d: %s", strings.Join(args, " "), result.code, strings.TrimSpace(result.stderr))
	}
	return result.stdout, result.stderr, nil
}

var worktreeSanitizePattern = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)
var worktreeTrimDashes = regexp.MustCompile(`^-+|-+$`)

func sanitizeWorktreeSegment(segment string) (string, error) {
	cleaned := worktreeSanitizePattern.ReplaceAllString(segment, "-")
	cleaned = worktreeTrimDashes.ReplaceAllString(cleaned, "")
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "", fmt.Errorf("Cannot derive a worktree name from %q.", segment)
	}
	return cleaned, nil
}

// WorktreeManager 管理会议成员的 worktree。
type WorktreeManager struct {
	repoRoot  string
	roomID    string
	worktrees map[string]MemberWorktree
	order     []string
	commonDir string
}

// NewWorktreeManager 创建管理器。
func NewWorktreeManager(repoRoot, roomID string) *WorktreeManager {
	return &WorktreeManager{
		repoRoot:  repoRoot,
		roomID:    roomID,
		worktrees: map[string]MemberWorktree{},
	}
}

// IsUsable 报告 repoRoot 是否位于至少有一次提交的 git 工作树内。
func (m *WorktreeManager) IsUsable(ctx context.Context) bool {
	inside := gitAllowFail(ctx, m.repoRoot, "rev-parse", "--is-inside-work-tree")
	if inside.code != 0 || strings.TrimSpace(inside.stdout) != "true" {
		return false
	}
	head := gitAllowFail(ctx, m.repoRoot, "rev-parse", "HEAD")
	return head.code == 0
}

func (m *WorktreeManager) worktreeBaseDir(ctx context.Context) (string, error) {
	if m.commonDir == "" {
		stdout, _, err := gitStrict(ctx, m.repoRoot, "rev-parse", "--git-common-dir")
		if err != nil {
			return "", err
		}
		common := strings.TrimSpace(stdout)
		if filepath.IsAbs(common) {
			m.commonDir = common
		} else {
			m.commonDir = filepath.Join(m.repoRoot, common)
		}
	}
	roomSegment, err := sanitizeWorktreeSegment(m.roomID)
	if err != nil {
		return "", err
	}
	return filepath.Join(m.commonDir, "tnt-meeting-worktrees", roomSegment), nil
}

// CreateFor 为成员创建（或返回已存在的）隔离检出。
func (m *WorktreeManager) CreateFor(ctx context.Context, memberID string) (MemberWorktree, error) {
	if existing, ok := m.worktrees[memberID]; ok {
		return existing, nil
	}
	headOut, _, err := gitStrict(ctx, m.repoRoot, "rev-parse", "HEAD")
	if err != nil {
		return MemberWorktree{}, err
	}
	baseCommit := strings.TrimSpace(headOut)
	roomSegment, err := sanitizeWorktreeSegment(m.roomID)
	if err != nil {
		return MemberWorktree{}, err
	}
	memberSegment, err := sanitizeWorktreeSegment(memberID)
	if err != nil {
		return MemberWorktree{}, err
	}
	branch := "tnt-meeting/" + roomSegment + "/" + memberSegment
	baseDir, err := m.worktreeBaseDir(ctx)
	if err != nil {
		return MemberWorktree{}, err
	}
	dir := filepath.Join(baseDir, memberSegment)
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return MemberWorktree{}, err
	}
	branchExists := gitAllowFail(ctx, m.repoRoot, "rev-parse", "--verify", branch).code == 0
	if _, err := os.Stat(dir); err == nil {
		return MemberWorktree{}, fmt.Errorf("Worktree path for member %s already exists: %s. Remove it or start a new meeting; refusing to reuse unknown state.", memberID, dir)
	}
	args := []string{"worktree", "add"}
	if !branchExists {
		args = append(args, "-b", branch)
	}
	args = append(args, dir)
	if branchExists {
		args = append(args, branch)
	} else {
		args = append(args, baseCommit)
	}
	if _, _, err := gitStrict(ctx, m.repoRoot, args...); err != nil {
		return MemberWorktree{}, err
	}
	worktree := MemberWorktree{MemberID: memberID, Path: dir, Branch: branch, BaseCommit: baseCommit}
	m.worktrees[memberID] = worktree
	m.order = append(m.order, memberID)
	return worktree, nil
}

// Get 返回成员的 worktree。
func (m *WorktreeManager) Get(memberID string) (MemberWorktree, bool) {
	worktree, ok := m.worktrees[memberID]
	return worktree, ok
}

// List 返回全部 worktree（按创建顺序）。
func (m *WorktreeManager) List() []MemberWorktree {
	out := make([]MemberWorktree, 0, len(m.order))
	for _, id := range m.order {
		out = append(out, m.worktrees[id])
	}
	return out
}

// CommitMemberWork 把成员留在工作树里的内容提交，使合并计划针对提交而非松散文件。
// 没有可提交内容时返回 false。
func (m *WorktreeManager) CommitMemberWork(ctx context.Context, memberID, message string) (bool, error) {
	worktree, err := m.require(memberID)
	if err != nil {
		return false, err
	}
	if _, _, err := gitStrict(ctx, worktree.Path, "add", "-A"); err != nil {
		return false, err
	}
	status, _, err := gitStrict(ctx, worktree.Path, "status", "--porcelain")
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(status) == "" {
		return false, nil
	}
	if _, _, err := gitStrict(ctx, worktree.Path,
		"-c", "user.name=TNT Meeting",
		"-c", "user.email=meeting@tnt.local",
		"commit", "-m", message,
	); err != nil {
		return false, err
	}
	return true, nil
}

// PlanMerge 生成 diff 与冲突预览，不触碰任何一棵树。
func (m *WorktreeManager) PlanMerge(ctx context.Context, memberID string) (MergePlan, error) {
	worktree, err := m.require(memberID)
	if err != nil {
		return MergePlan{}, err
	}
	if _, err := m.CommitMemberWork(ctx, memberID, fmt.Sprintf("meeting: %s work", memberID)); err != nil {
		return MergePlan{}, err
	}
	commitRange := worktree.BaseCommit + "..." + worktree.Branch
	names, _, err := gitStrict(ctx, m.repoRoot, "diff", "--name-only", commitRange)
	if err != nil {
		return MergePlan{}, err
	}
	stat, _, err := gitStrict(ctx, m.repoRoot, "diff", "--stat", commitRange)
	if err != nil {
		return MergePlan{}, err
	}
	changedFiles := []string{}
	for _, line := range strings.Split(names, "\n") {
		if line != "" {
			changedFiles = append(changedFiles, line)
		}
	}

	// merge-tree 在不触碰宿主树的情况下计算合并；退出码 1 表示冲突，
	// --name-only 在树 oid 行之后列出冲突路径。
	merged := gitAllowFail(ctx, m.repoRoot, "merge-tree", "--write-tree", "--name-only", "HEAD", worktree.Branch)
	conflicts := []string{}
	if merged.code == 1 {
		lines := strings.Split(merged.stdout, "\n")
		end := -1
		for index, line := range lines {
			if index > 0 && strings.TrimSpace(line) == "" {
				end = index
				break
			}
		}
		var conflictLines []string
		if end == -1 {
			conflictLines = lines
		} else {
			conflictLines = lines[:end]
		}
		if len(conflictLines) > 1 {
			conflictLines = conflictLines[1:]
		} else {
			conflictLines = nil
		}
		for _, line := range conflictLines {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" {
				conflicts = append(conflicts, trimmed)
			}
		}
	} else if merged.code != 0 {
		tail := strings.TrimSpace(merged.stderr)
		if tail == "" {
			tail = strings.TrimSpace(merged.stdout)
		}
		return MergePlan{}, fmt.Errorf("Could not compute merge preview for %s: %s", memberID, tail)
	}
	return MergePlan{
		MemberID:     memberID,
		Branch:       worktree.Branch,
		ChangedFiles: changedFiles,
		DiffStat:     strings.TrimSpace(stat),
		Conflicts:    conflicts,
		Empty:        len(changedFiles) == 0,
	}, nil
}

// ApplyMerge 把成员分支合并进宿主检出。需要显式确认与干净无冲突的计划；
// 其余情况拒绝并说明原因，两棵树都保持原样。
func (m *WorktreeManager) ApplyMerge(ctx context.Context, memberID string, confirmed bool) (MergePlan, error) {
	if !confirmed {
		return MergePlan{}, fmt.Errorf("Merging member %s needs explicit host confirmation. Review the merge plan first, then confirm.", memberID)
	}
	plan, err := m.PlanMerge(ctx, memberID)
	if err != nil {
		return MergePlan{}, err
	}
	if plan.Empty {
		return MergePlan{}, fmt.Errorf("Member %s has no changes to merge.", memberID)
	}
	if len(plan.Conflicts) > 0 {
		return MergePlan{}, fmt.Errorf("Merging member %s would conflict in: %s. Resolve in the member worktree or merge manually; nothing was applied.", memberID, strings.Join(plan.Conflicts, ", "))
	}
	dirty, _, err := gitStrict(ctx, m.repoRoot, "status", "--porcelain")
	if err != nil {
		return MergePlan{}, err
	}
	if strings.TrimSpace(dirty) != "" {
		return MergePlan{}, errors.New("Host checkout has uncommitted changes; commit or stash them before merging a member branch.")
	}
	merge := gitAllowFail(ctx, m.repoRoot,
		"-c", "user.name=TNT Meeting",
		"-c", "user.email=meeting@tnt.local",
		"merge", "--no-ff", "-m", fmt.Sprintf("meeting: merge member %s (%s)", memberID, plan.Branch),
		plan.Branch,
	)
	if merge.code != 0 {
		gitAllowFail(ctx, m.repoRoot, "merge", "--abort")
		output := strings.TrimSpace(merge.stderr)
		if output == "" {
			output = strings.TrimSpace(merge.stdout)
		}
		return MergePlan{}, fmt.Errorf("Merge of member %s failed and was aborted: %s", memberID, output)
	}
	return plan, nil
}

// Remove 删除成员 worktree 及其分支；未强制时 git 会拒绝删除未合并分支。
func (m *WorktreeManager) Remove(ctx context.Context, memberID string, force bool) error {
	worktree, err := m.require(memberID)
	if err != nil {
		return err
	}
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, worktree.Path)
	if _, _, err := gitStrict(ctx, m.repoRoot, args...); err != nil {
		return err
	}
	flag := "-d"
	if force {
		flag = "-D"
	}
	gitAllowFail(ctx, m.repoRoot, "branch", flag, worktree.Branch)
	delete(m.worktrees, memberID)
	for i, id := range m.order {
		if id == memberID {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	return nil
}

func (m *WorktreeManager) require(memberID string) (MemberWorktree, error) {
	worktree, ok := m.worktrees[memberID]
	if !ok {
		return MemberWorktree{}, fmt.Errorf("Member %s has no isolated worktree.", memberID)
	}
	return worktree, nil
}
