// 文件说明：封装 GitHub REST API 调用，用于拉取开放 Pull Request 与提交检查运行信息。
package vcs

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// CheckRun 表示一条 GitHub check-run（CI 检查）记录。
type CheckRun struct {
	ID          int64  `json:"id,omitempty"`
	Name        string `json:"name"`
	Status      string `json:"status,omitempty"`
	Conclusion  string `json:"conclusion,omitempty"`
	URL         string `json:"url,omitempty"`
	DetailsURL  string `json:"detailsUrl,omitempty"`
	App         string `json:"app,omitempty"`
	Summary     string `json:"summary,omitempty"`
	StartedAt   string `json:"startedAt,omitempty"`
	CompletedAt string `json:"completedAt,omitempty"`
	PR          int    `json:"pr,omitempty"`
	Repository  string `json:"repository,omitempty"`
}

// GitHubBaseURL 返回 GitHub API 基地址；测试时可通过 BAREZEN_GITHUB_API 指向模拟服务。
func GitHubBaseURL() string {
	if v := strings.TrimSpace(os.Getenv("BAREZEN_GITHUB_API")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return "https://api.github.com"
}

var githubHTTPClient = &http.Client{Timeout: 15 * time.Second}

// githubRequest 发起 GitHub REST GET 请求并把 JSON 响应解码到 out。
func githubRequest(token, path string, out any) error {
	req, err := http.NewRequest(http.MethodGet, GitHubBaseURL()+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "tnt")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := githubHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		msg := strings.TrimSpace(string(body))
		if msg == "" {
			msg = resp.Status
		}
		return fmt.Errorf("github: GET %s: 状态码 %d: %s", path, resp.StatusCode, msg)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("github: 解析响应失败: %w", err)
	}
	return nil
}

// gitHubPull 是 GitHub pulls 接口返回的原始字段子集。
type gitHubPull struct {
	ID        int64  `json:"id"`
	Number    int    `json:"number"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	State     string `json:"state"`
	HTMLURL   string `json:"html_url"`
	Draft     bool   `json:"draft"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	User      struct {
		Login string `json:"login"`
	} `json:"user"`
	Head struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

// FetchPullRequests 通过 GitHub API 拉取指定仓库的开放 PR 列表。
func FetchPullRequests(token, owner, repo string) ([]PullRequest, error) {
	owner = strings.TrimSpace(owner)
	repo = strings.TrimSpace(repo)
	if owner == "" || repo == "" {
		return nil, fmt.Errorf("github: 缺少仓库所有者或名称")
	}
	path := fmt.Sprintf("/repos/%s/%s/pulls", url.PathEscape(owner), url.PathEscape(repo))
	var raw []gitHubPull
	if err := githubRequest(token, path, &raw); err != nil {
		return nil, err
	}
	// 统一转换为内部 PR 结构，保证空列表也返回非 nil。
	prs := make([]PullRequest, 0, len(raw))
	for _, item := range raw {
		prs = append(prs, PullRequest{
			ID:         strconv.FormatInt(item.ID, 10),
			Number:     item.Number,
			Title:      item.Title,
			Repository: owner + "/" + repo,
			Author:     item.User.Login,
			Branch:     item.Head.Ref,
			Base:       item.Base.Ref,
			State:      item.State,
			URL:        item.HTMLURL,
			Body:       item.Body,
			HeadSHA:    item.Head.SHA,
			Draft:      item.Draft,
			CreatedAt:  item.CreatedAt,
			UpdatedAt:  item.UpdatedAt,
		})
	}
	return prs, nil
}

// gitHubCheckRun 是 GitHub check-runs 接口返回的原始字段子集。
type gitHubCheckRun struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	Conclusion  string `json:"conclusion"`
	HTMLURL     string `json:"html_url"`
	DetailsURL  string `json:"details_url"`
	StartedAt   string `json:"started_at"`
	CompletedAt string `json:"completed_at"`
	App         struct {
		Name string `json:"name"`
	} `json:"app"`
	Output struct {
		Title   string `json:"title"`
		Summary string `json:"summary"`
	} `json:"output"`
}

// FetchCheckRuns 通过 GitHub API 拉取某个提交上的检查运行列表。
func FetchCheckRuns(token, owner, repo, sha string) ([]CheckRun, error) {
	owner = strings.TrimSpace(owner)
	repo = strings.TrimSpace(repo)
	sha = strings.TrimSpace(sha)
	if owner == "" || repo == "" || sha == "" {
		return nil, fmt.Errorf("github: 缺少仓库信息或提交 SHA")
	}
	path := fmt.Sprintf("/repos/%s/%s/commits/%s/check-runs",
		url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(sha))
	var resp struct {
		TotalCount int              `json:"total_count"`
		CheckRuns  []gitHubCheckRun `json:"check_runs"`
	}
	if err := githubRequest(token, path, &resp); err != nil {
		return nil, err
	}
	// 输出统一结构，空列表保持非 nil 便于前端直接消费。
	checks := make([]CheckRun, 0, len(resp.CheckRuns))
	for _, item := range resp.CheckRuns {
		summary := strings.TrimSpace(item.Output.Title)
		if summary == "" {
			summary = strings.TrimSpace(item.Output.Summary)
		}
		checks = append(checks, CheckRun{
			ID:          item.ID,
			Name:        item.Name,
			Status:      item.Status,
			Conclusion:  item.Conclusion,
			URL:         item.HTMLURL,
			DetailsURL:  item.DetailsURL,
			App:         item.App.Name,
			Summary:     summary,
			StartedAt:   item.StartedAt,
			CompletedAt: item.CompletedAt,
		})
	}
	return checks, nil
}
