// 文件说明：为评审与变更界面读取 Git 工作区状态，通过调用 git 命令实现；
// 当工作区不存在或不是 Git 仓库时，所有接口均优雅降级为空结果。
package vcs

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// File 描述工作区中某个已变更文件的信息。
type File struct {
	Path      string `json:"path"`
	OldPath   string `json:"oldPath,omitempty"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Staged    bool   `json:"staged"`
	Untracked bool   `json:"untracked,omitempty"`
}

// StatusResult 表示工作区状态快照。
type StatusResult struct {
	Workspace string `json:"workspace"`
	IsRepo    bool   `json:"isRepo"`
	Branch    string `json:"branch,omitempty"`
	Files     []File `json:"files"`
}

// Branch 描述一个本地 Git 分支。
type Branch struct {
	Name    string `json:"name"`
	Current bool   `json:"current"`
}

// PullRequest 是通过 BAREZEN_REVIEW_PRS 环境变量提供的 PR 摘要。
type PullRequest struct {
	ID           string   `json:"id,omitempty"`
	Number       int      `json:"number,omitempty"`
	Title        string   `json:"title"`
	Repository   string   `json:"repository,omitempty"`
	Author       string   `json:"author,omitempty"`
	Branch       string   `json:"branch,omitempty"`
	Base         string   `json:"base,omitempty"`
	State        string   `json:"state,omitempty"`
	URL          string   `json:"url,omitempty"`
	Body         string   `json:"body,omitempty"`
	HeadSHA      string   `json:"headSha,omitempty"`
	Draft        bool     `json:"draft,omitempty"`
	Additions    int      `json:"additions,omitempty"`
	Deletions    int      `json:"deletions,omitempty"`
	ChangedFiles int      `json:"changedFiles,omitempty"`
	Reviewers    []string `json:"reviewers,omitempty"`
	CreatedAt    string   `json:"createdAt,omitempty"`
	UpdatedAt    string   `json:"updatedAt,omitempty"`
}

// WorkspaceRoot 返回 BAREZEN_WORKSPACE 指定的工作区目录，缺省使用当前目录。
func WorkspaceRoot() string {
	if dir := strings.TrimSpace(os.Getenv("BAREZEN_WORKSPACE")); dir != "" {
		return dir
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "."
	}
	return cwd
}

// git 在指定目录执行 git 命令，禁用交互提示并强制英文输出，返回标准输出。
func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "GIT_TERMINAL_PROMPT=0")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), err
}

// isRepo 判断目录是否为 Git 仓库工作树。
func isRepo(dir string) bool {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return false
	}
	out, err := git(dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

// hasHead 判断仓库是否已经存在 HEAD 提交。
func hasHead(dir string) bool {
	_, err := git(dir, "rev-parse", "--verify", "--quiet", "HEAD")
	return err == nil
}

// currentBranch 获取当前分支名，处于游离 HEAD 时回退为短提交 ID。
func currentBranch(dir string) string {
	if out, err := git(dir, "symbolic-ref", "--short", "HEAD"); err == nil {
		if name := strings.TrimSpace(out); name != "" {
			return name
		}
	}
	if out, err := git(dir, "rev-parse", "--short", "HEAD"); err == nil {
		if name := strings.TrimSpace(out); name != "" {
			return name
		}
	}
	return ""
}

// Status 返回工作区变更文件列表及增删行数统计。
func Status() StatusResult {
	dir := WorkspaceRoot()
	res := StatusResult{Workspace: dir, Files: []File{}}
	if !isRepo(dir) {
		return res
	}
	res.IsRepo = true
	res.Branch = currentBranch(dir)

	// 解析 git status 的机器可读输出，识别暂存、未跟踪与重命名状态。
	out, err := git(dir, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return res
	}
	tokens := strings.Split(out, "\x00")
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if len(tok) < 4 {
			continue
		}
		x, y := tok[0], tok[1]
		path := tok[3:]
		f := File{
			Path:      path,
			Status:    strings.TrimSpace(string([]byte{x, y})),
			Staged:    x != ' ' && x != '?',
			Untracked: x == '?' && y == '?',
		}
		if x == 'R' || x == 'C' || y == 'R' || y == 'C' {
			if i+1 < len(tokens) {
				i++
				f.OldPath = tokens[i]
			}
		}
		res.Files = append(res.Files, f)
	}

	// 为已跟踪文件填充增删行数，未跟踪文件直接统计行数。
	stats := lineStats(dir)
	for i := range res.Files {
		f := &res.Files[i]
		if f.Untracked {
			f.Additions = countLines(filepath.Join(dir, f.Path))
			continue
		}
		if s, ok := stats[f.Path]; ok {
			f.Additions, f.Deletions = s.add, s.del
		} else if f.OldPath != "" {
			if s, ok := stats[f.OldPath]; ok {
				f.Additions, f.Deletions = s.add, s.del
			}
		}
	}
	// 按路径排序，保证输出顺序稳定。
	sort.Slice(res.Files, func(i, j int) bool { return res.Files[i].Path < res.Files[j].Path })
	return res
}

// numStat 保存单个文件的新增与删除行数。
type numStat struct {
	add int
	del int
}

// lineStats 通过 git diff --numstat 汇总各文件的新增与删除行数，兼容尚无提交的仓库。
func lineStats(dir string) map[string]numStat {
	stats := map[string]numStat{}
	var outs []string
	if hasHead(dir) {
		if out, err := git(dir, "diff", "--numstat", "HEAD", "--"); err == nil {
			outs = append(outs, out)
		}
	} else {
		for _, args := range [][]string{
			{"diff", "--numstat", "--cached", "--"},
			{"diff", "--numstat", "--"},
		} {
			if out, err := git(dir, args...); err == nil {
				outs = append(outs, out)
			}
		}
	}
	for _, out := range outs {
		for _, line := range strings.Split(out, "\n") {
			parts := strings.SplitN(line, "\t", 3)
			if len(parts) != 3 {
				continue
			}
			add := parseNum(parts[0])
			del := parseNum(parts[1])
			path := parts[2]
			if strings.Contains(path, " => ") {
				path = renameTarget(path)
			}
			cur := stats[path]
			cur.add += add
			cur.del += del
			stats[path] = cur
		}
	}
	return stats
}

// parseNum 将数字字符串解析为整数，失败或二进制文件标记（-）时返回 0。
func parseNum(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

// renameTarget 将 git 的 "old => new" 或 "dir/{old => new}" 重命名表示折叠为新的路径。
func renameTarget(path string) string {
	i := strings.Index(path, "{")
	j := strings.LastIndex(path, "}")
	if i >= 0 && j > i {
		inner := path[i+1 : j]
		if k := strings.Index(inner, " => "); k >= 0 {
			return path[:i] + inner[k+4:] + path[j+1:]
		}
	}
	parts := strings.Split(path, " => ")
	return parts[len(parts)-1]
}

// countLines 统计文本文件行数，跳过目录、超大文件、二进制文件与读取失败的情况。
func countLines(path string) int {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || st.Size() > 5<<20 {
		return 0
	}
	b, err := os.ReadFile(path)
	if err != nil || bytes.IndexByte(b, 0) >= 0 {
		return 0
	}
	if len(b) == 0 {
		return 0
	}
	n := bytes.Count(b, []byte{'\n'})
	if b[len(b)-1] != '\n' {
		n++
	}
	return n
}

// Diff 返回单个路径的统一差异，路径为空时返回整个工作区的差异。
func Diff(path string) (string, error) {
	dir := WorkspaceRoot()
	if !isRepo(dir) {
		return "", nil
	}
	clean, ok := cleanRelPath(path)
	if !ok {
		return "", nil
	}
	// 路径为空时输出整个工作区差异：有 HEAD 时对比 HEAD，否则拼接暂存区与工作区差异。
	if clean == "" {
		if hasHead(dir) {
			out, err := git(dir, "diff", "HEAD", "--")
			return out, err
		}
		cached, _ := git(dir, "diff", "--cached", "--")
		unstaged, _ := git(dir, "diff", "--")
		return cached + unstaged, nil
	}
	// 未跟踪文件通过与 /dev/null 比较来生成新增差异。
	if isUntracked(dir, clean) {
		out, err := git(dir, "diff", "--no-index", "--", "/dev/null", clean)
		if err != nil {
			if _, ok := err.(*exec.ExitError); !ok {
				return "", nil
			}
			if out == "" {
				return "", nil
			}
		}
		return out, nil
	}
	if hasHead(dir) {
		out, err := git(dir, "diff", "HEAD", "--", clean)
		return out, err
	}
	cached, _ := git(dir, "diff", "--cached", "--", clean)
	unstaged, _ := git(dir, "diff", "--", clean)
	return cached + unstaged, nil
}

// cleanRelPath 清理并校验相对路径，拒绝绝对路径与越出工作区的上级路径。
func cleanRelPath(path string) (string, bool) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", true
	}
	path = filepath.ToSlash(path)
	if strings.HasPrefix(path, "/") {
		return "", false
	}
	clean := filepath.ToSlash(filepath.Clean(path))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	return clean, true
}

// isUntracked 判断指定路径是否为未跟踪文件。
func isUntracked(dir, path string) bool {
	out, err := git(dir, "status", "--porcelain=v1", "--", path)
	if err != nil {
		return false
	}
	return strings.HasPrefix(strings.TrimLeft(out, " "), "??")
}

// Branches 列出所有本地分支，并标记当前所在分支。
func Branches() ([]Branch, error) {
	dir := WorkspaceRoot()
	branches := []Branch{}
	if !isRepo(dir) {
		return branches, nil
	}
	// 解析 git for-each-ref 输出，首字段为 HEAD 标记，次字段为分支名。
	out, err := git(dir, "for-each-ref", "--format=%(HEAD)%09%(refname:short)", "refs/heads")
	if err != nil {
		return branches, nil
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 || parts[1] == "" {
			continue
		}
		branches = append(branches, Branch{Name: parts[1], Current: parts[0] == "*"})
	}
	return branches, nil
}

// PullRequests 从 BAREZEN_REVIEW_PRS（或 BAREZEN_PRS）环境变量读取 PR 摘要列表。
// 支持 JSON 数组、包含 "prs" 数组的对象或单个 PR 对象。
// 缺失或非法 JSON 返回空切片，且不发起任何网络请求。
func PullRequests() []PullRequest {
	raw := strings.TrimSpace(os.Getenv("BAREZEN_REVIEW_PRS"))
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv("BAREZEN_PRS"))
	}
	prs := []PullRequest{}
	if raw == "" {
		return prs
	}
	// 优先按数组解析。
	if err := json.Unmarshal([]byte(raw), &prs); err == nil {
		if prs == nil {
			prs = []PullRequest{}
		}
		return prs
	}
	// 其次尝试解析包装对象（prs 或 pullRequests 字段）。
	var wrapped struct {
		PRs          []PullRequest `json:"prs"`
		PullRequests []PullRequest `json:"pullRequests"`
	}
	if err := json.Unmarshal([]byte(raw), &wrapped); err == nil {
		if wrapped.PRs != nil {
			return wrapped.PRs
		}
		if wrapped.PullRequests != nil {
			return wrapped.PullRequests
		}
	}
	// 最后尝试作为单个 PR 对象解析，且要求标题非空。
	var one PullRequest
	if err := json.Unmarshal([]byte(raw), &one); err == nil && one.Title != "" {
		return []PullRequest{one}
	}
	return prs
}
