// 从 GitHub 直接读取一个 pull request（元数据、diff 与行号索引），并把它
// 的 head 提交抓进本地对象库，供评审工作树读取 PR 自己的树。
//
// 来源：extensions/cli/src/commands/review/prTarget.ts
package review

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// PullRequestMeta 是一个 PR 的元数据。
type PullRequestMeta struct {
	Number      int    `json:"number"`
	URL         string `json:"url"`
	Title       string `json:"title"`
	BaseRefName string `json:"baseRefName"`
	HeadRefName string `json:"headRefName"`
	HeadRefOid  string `json:"headRefOid"`
	Owner       string `json:"owner"`
	Repo        string `json:"repo"`
}

// PullRequestReviewTarget 是 PR 评审目标。
type PullRequestReviewTarget struct {
	Meta        PullRequestMeta
	DiffContext DiffContext
	// DiffIndex 是 diff 覆盖的每一行，用于判断评论可挂在哪。
	DiffIndex *DiffLineIndex
}

// PRUrlRef 是从 PR URL 解析出的 owner/repo/number。
type PRUrlRef struct {
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

type pullRequestView struct {
	Number      int    `json:"number"`
	URL         string `json:"url"`
	Title       string `json:"title"`
	BaseRefName string `json:"baseRefName"`
	HeadRefName string `json:"headRefName"`
	HeadRefOid  string `json:"headRefOid"`
}

// commandError 取子进程错误里对用户最有用的文本：stderr 优先，其次错误消息。
func commandError(err error, stderr string) string {
	if text := strings.TrimSpace(stderr); text != "" {
		return text
	}
	if err != nil {
		if message := err.Error(); message != "" {
			return message
		}
	}
	return fmt.Sprint(err)
}

func runGh(args []string) (string, error) {
	stdout, stderr, err := execFileSync("gh", args, execOptions{MaxBuffer: 50 * 1024 * 1024})
	if err != nil {
		return "", errors.New(commandError(err, stderr))
	}
	return stdout, nil
}

var pullRequestURLPattern = regexp.MustCompile(`^https://github\.com/([^/]+)/([^/]+)/pull/(\d+)`)

// ParsePullRequestURL 解析 GitHub PR URL；不是 PR URL 时 ok=false。
func ParsePullRequestURL(rawURL string) (PRUrlRef, bool) {
	match := pullRequestURLPattern.FindStringSubmatch(rawURL)
	if match == nil {
		return PRUrlRef{}, false
	}
	number, _ := strconv.Atoi(match[3])
	return PRUrlRef{Owner: match[1], Repo: match[2], Number: number}, true
}

var diffGitHeaderPattern = regexp.MustCompile(`^diff --git a/(.+) b/(.+)$`)

func changedFilesFromDiff(diff string) []string {
	files := make([]string, 0)
	seen := map[string]struct{}{}
	for _, line := range strings.Split(diff, "\n") {
		match := diffGitHeaderPattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		path := match[2]
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		files = append(files, path)
	}
	return files
}

// LoadPullRequest 不依赖本地分支，直接从 gh 读取 PR 的元数据与 diff。
func LoadPullRequest(ref string) (PullRequestReviewTarget, error) {
	if strings.HasPrefix(ref, "-") {
		return PullRequestReviewTarget{}, errors.New(i18n.T("review.prInvalidReference", map[string]any{"ref": ref}))
	}

	viewRaw, err := runGh([]string{
		"pr", "view", ref,
		"--json", "number,url,title,baseRefName,headRefName,headRefOid",
	})
	if err != nil {
		return PullRequestReviewTarget{}, err
	}
	var view pullRequestView
	if err := json.Unmarshal([]byte(viewRaw), &view); err != nil {
		return PullRequestReviewTarget{}, err
	}
	parsed, ok := ParsePullRequestURL(view.URL)
	if !ok {
		return PullRequestReviewTarget{}, errors.New(i18n.T("review.prUrlUnparsed", map[string]any{"url": view.URL}))
	}

	meta := PullRequestMeta{
		Number:      view.Number,
		URL:         view.URL,
		Title:       view.Title,
		BaseRefName: view.BaseRefName,
		HeadRefName: view.HeadRefName,
		HeadRefOid:  view.HeadRefOid,
		Owner:       parsed.Owner,
		Repo:        parsed.Repo,
	}

	fullDiff, err := runGh([]string{"pr", "diff", strconv.Itoa(meta.Number)})
	if err != nil {
		return PullRequestReviewTarget{}, err
	}
	diffIndex := IndexDiffLines(fullDiff)
	changedFiles := changedFilesFromDiff(fullDiff)
	truncated := jsLength(fullDiff) > MaxDiffSize
	diff := fullDiff
	if truncated {
		diff = jsSlice(fullDiff, MaxDiffSize)
	}

	statLines := make([]string, 0, len(changedFiles))
	for _, path := range changedFiles {
		statLines = append(statLines, " "+path)
	}
	diffContext := DiffContext{
		BaseBranch:   meta.BaseRefName,
		Diff:         diff,
		ChangedFiles: changedFiles,
		Stat:         strings.Join(statLines, "\n"),
		Truncated:    truncated,
	}

	return PullRequestReviewTarget{Meta: meta, DiffContext: diffContext, DiffIndex: diffIndex}, nil
}

// FetchPullRequestHead 把 PR 的 head 提交抓到本地对象库，返回其 sha。
func FetchPullRequestHead(number int) (string, error) {
	if _, stderr, err := execFileSync("git", []string{"fetch", "--no-tags", "origin", fmt.Sprintf("pull/%d/head", number)}, execOptions{}); err != nil {
		return "", errors.New(commandError(err, stderr))
	}
	stdout, stderr, err := execFileSync("git", []string{"rev-parse", "FETCH_HEAD"}, execOptions{})
	if err != nil {
		return "", errors.New(commandError(err, stderr))
	}
	return strings.TrimSpace(stdout), nil
}
