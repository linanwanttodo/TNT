// GitHub Issues 上下文提供者：按仓库与 issue 号取 issue 正文与评论，并列出仓库 issue。
//
// 来源：core/context/providers/GitHubIssuesContextProvider.ts
package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
)

// GitHubIssuesContextProvider 提供 GitHub issue 内容。
type GitHubIssuesContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var githubIssuesDescription = core.ContextProviderDescription{
	Title:        "issue",
	DisplayTitle: "GitHub Issues",
	Description:  "Reference GitHub issues",
	Type:         core.ContextProviderTypeSubmenu,
}

// NewGitHubIssuesContextProvider 创建 issue 提供者。
func NewGitHubIssuesContextProvider(options map[string]any) *GitHubIssuesContextProvider {
	return &GitHubIssuesContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, githubIssuesDescription),
	}
}

// DeprecationMessage 返回弃用提示。
func (p *GitHubIssuesContextProvider) DeprecationMessage() *string {
	message := "The GitHub issues context provider is now deprecated and will be removed in a later version. Please consider using the GitHub MCP server (https://github.com/linanwanttodo/TNT/anthropic/github-mcp) instead."
	return &message
}

// githubAPIBaseURL 跟随 options.domain（GitHub Enterprise 为 https://<domain>/api/v3）。
func (p *GitHubIssuesContextProvider) apiBaseURL() string {
	if domain := providerStringOption(p.Options, "domain", ""); domain != "" {
		return "https://" + domain + "/api/v3"
	}
	return "https://api.github.com"
}

func (p *GitHubIssuesContextProvider) authHeaders() map[string]string {
	headers := map[string]string{
		"Accept":       "application/vnd.github+json",
		"Content-Type": "application/json",
	}
	if token := providerStringOption(p.Options, "githubToken", ""); token != "" {
		headers["Authorization"] = "token " + token
	}
	return headers
}

type githubIssue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
}

type githubIssueComment struct {
	Body string `json:"body"`
}

// GetContextItems 读取 issue（含评论）并拼成 markdown。
func (p *GitHubIssuesContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	var ref struct {
		Owner       string `json:"owner"`
		Repo        string `json:"repo"`
		IssueNumber int    `json:"issue_number"`
	}
	if err := json.Unmarshal([]byte(query), &ref); err != nil {
		return nil, err
	}
	base := fmt.Sprintf("%s/repos/%s/%s/issues/%d", p.apiBaseURL(), url.PathEscape(ref.Owner), url.PathEscape(ref.Repo), ref.IssueNumber)

	issueResponse, err := doFetch(ctx, extras.Fetch, base, "GET", p.authHeaders(), nil)
	if err != nil {
		return nil, err
	}
	if !issueResponse.OK {
		return nil, fmt.Errorf("GitHub issue request failed (%d): %s", issueResponse.Status, issueResponse.StatusText)
	}
	var issue githubIssue
	if err := issueResponse.decodeJSON(&issue); err != nil {
		return nil, err
	}

	commentsResponse, err := doFetch(ctx, extras.Fetch, base+"/comments", "GET", p.authHeaders(), nil)
	if err != nil {
		return nil, err
	}
	if !commentsResponse.OK {
		return nil, fmt.Errorf("GitHub issue comments request failed (%d): %s", commentsResponse.Status, commentsResponse.StatusText)
	}
	var comments []githubIssueComment
	if err := commentsResponse.decodeJSON(&comments); err != nil {
		return nil, err
	}

	content := fmt.Sprintf("# GitHub Issue #%d in %s/%s", issue.Number, ref.Owner, ref.Repo)
	parts := []string{}
	if issue.Body != "" {
		parts = append(parts, issue.Body)
	} else {
		parts = append(parts, "No description")
	}
	for _, comment := range comments {
		parts = append(parts, comment.Body)
	}
	content += "\n\n" + strings.Join(parts, "\n\n---\n\n")

	return []core.ContextItem{{
		Name:        issue.Title,
		Content:     content,
		Description: fmt.Sprintf("#%d", issue.Number),
	}}, nil
}

// LoadSubmenuItems 列出 options.repos 中每个仓库的 issue。
func (p *GitHubIssuesContextProvider) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	repos, ok := p.Options["repos"].([]any)
	if !ok {
		return []core.ContextSubmenuItem{}, nil
	}
	allIssues := []core.ContextSubmenuItem{}
	for _, rawRepo := range repos {
		repo, ok := rawRepo.(map[string]any)
		if !ok {
			continue
		}
		owner, _ := repo["owner"].(string)
		repoName, _ := repo["repo"].(string)
		state, _ := repo["type"].(string)
		if state == "" {
			state = "open"
		}
		target := fmt.Sprintf("%s/repos/%s/%s/issues?state=%s", p.apiBaseURL(), url.PathEscape(owner), url.PathEscape(repoName), url.QueryEscape(state))
		response, err := doFetch(ctx, args.Fetch, target, "GET", p.authHeaders(), nil)
		if err != nil {
			return nil, err
		}
		if !response.OK {
			return nil, errors.New("GitHub issues request failed: " + response.StatusText)
		}
		var issues []githubIssue
		if err := response.decodeJSON(&issues); err != nil {
			return nil, err
		}
		for _, issue := range issues {
			idJSON, _ := json.Marshal(map[string]any{
				"owner":        owner,
				"repo":         repoName,
				"issue_number": issue.Number,
			})
			allIssues = append(allIssues, core.ContextSubmenuItem{
				Title:       issue.Title,
				Description: fmt.Sprintf("#%d", issue.Number),
				ID:          string(idJSON),
			})
		}
	}
	return allIssues, nil
}
