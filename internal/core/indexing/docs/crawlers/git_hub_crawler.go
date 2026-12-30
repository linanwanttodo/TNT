// GitHub 仓库 Markdown 抓取器：通过 GitHub REST API 遍历仓库并拉取 raw 内容。
// 来源：core/indexing/docs/crawlers/GitHubCrawler.ts
package crawlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// GitHubCrawler 抓取 GitHub 仓库中的 Markdown 文件。
type GitHubCrawler struct {
	startURL    *url.URL
	githubToken *string
	maxPages    int

	// 测试可替换的抓取钩子。
	defaultBranchFn func(ctx context.Context, owner, repo string) (string, error)
	repoPathsFn     func(ctx context.Context, owner, repo, branch string) ([]string, error)
	fileContentFn   func(ctx context.Context, path, owner, repo string) (string, error)
}

var (
	markdownFileRe = regexp.MustCompile(`\.(md|mdx)$`)
	filesToSkipRes = []*regexp.Regexp{
		regexp.MustCompile(`TEMPLATE\.md$`),
		regexp.MustCompile(`template\.md$`),
	}
)

// NewGitHubCrawler 创建抓取器；maxPages<=0 时默认 500。
func NewGitHubCrawler(startURL *url.URL, githubToken *string, maxPages int) *GitHubCrawler {
	if maxPages <= 0 {
		maxPages = 500
	}
	return &GitHubCrawler{startURL: startURL, githubToken: githubToken, maxPages: maxPages}
}

// Crawl 抓取仓库内 Markdown 页面。
func (c *GitHubCrawler) Crawl(ctx context.Context) ([]PageData, error) {
	parts := strings.Split(c.startURL.Path, "/")
	if len(parts) < 3 {
		return nil, fmt.Errorf("invalid GitHub repository URL: %s", c.startURL.String())
	}
	owner, repo := parts[1], parts[2]
	branch, err := c.getGithubRepoDefaultBranch(ctx, owner, repo)
	if err != nil {
		return nil, err
	}
	paths, err := c.getGitHubRepoPaths(ctx, owner, repo, branch)
	if err != nil {
		return nil, err
	}

	pages := []PageData{}
	pageCount := 0
	for _, filePath := range paths {
		if pageCount >= c.maxPages {
			fmt.Printf("[GitHubCrawler] Page cap reached (%d), stopping crawl\n", c.maxPages)
			break
		}
		skip := false
		for _, skipRe := range filesToSkipRes {
			if skipRe.MatchString(filePath) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		pageCount++
		content, contentErr := c.getGithubRepoFileContent(ctx, filePath, owner, repo)
		if contentErr != nil {
			content = ""
		}
		fullURL := *c.startURL
		fullURL.Path += "/tree/" + branch + "/" + filePath
		pages = append(pages, PageData{Path: filePath, URL: fullURL.String(), Content: content})
	}
	return pages, nil
}

func (c *GitHubCrawler) apiRequest(ctx context.Context, rawURL, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "tnt")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if c.githubToken != nil && *c.githubToken != "" {
		req.Header.Set("Authorization", "Bearer "+*c.githubToken)
	}
	return http.DefaultClient.Do(req)
}

func (c *GitHubCrawler) getGithubRepoDefaultBranch(ctx context.Context, owner, repo string) (string, error) {
	if c.defaultBranchFn != nil {
		return c.defaultBranchFn(ctx, owner, repo)
	}
	response, err := c.apiRequest(ctx, fmt.Sprintf("https://api.github.com/repos/%s/%s", owner, repo), "application/vnd.github+json")
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("GitHub API error: %s", response.Status)
	}
	var payload struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return "", err
	}
	return payload.DefaultBranch, nil
}

func (c *GitHubCrawler) getGitHubRepoPaths(ctx context.Context, owner, repo, branch string) ([]string, error) {
	if c.repoPathsFn != nil {
		return c.repoPathsFn(ctx, owner, repo, branch)
	}
	response, err := c.apiRequest(ctx,
		fmt.Sprintf("https://api.github.com/repos/%s/%s/git/trees/%s?recursive=true", owner, repo, url.PathEscape(branch)),
		"application/vnd.github+json",
	)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("GitHub API error: %s", response.Status)
	}
	var payload struct {
		Tree []struct {
			Path string `json:"path"`
			Type string `json:"type"`
		} `json:"tree"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return nil, err
	}
	paths := []string{}
	for _, entry := range payload.Tree {
		if entry.Type == "blob" && markdownFileRe.MatchString(entry.Path) {
			paths = append(paths, entry.Path)
		}
	}
	return paths, nil
}

func (c *GitHubCrawler) getGithubRepoFileContent(ctx context.Context, filePath, owner, repo string) (string, error) {
	if c.fileContentFn != nil {
		return c.fileContentFn(ctx, filePath, owner, repo)
	}
	escapedPath := strings.Join(escapePathSegments(filePath), "/")
	response, err := c.apiRequest(ctx,
		fmt.Sprintf("https://api.github.com/repos/%s/%s/contents/%s", owner, repo, escapedPath),
		"application/vnd.github.raw+json",
	)
	if err != nil {
		fmt.Println("Error fetching file contents:", err)
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		err := fmt.Errorf("GitHub API error: %s", response.Status)
		fmt.Println("Error fetching file contents:", err)
		return "", err
	}
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func escapePathSegments(filePath string) []string {
	segments := strings.Split(filePath, "/")
	for i, segment := range segments {
		segments[i] = url.PathEscape(segment)
	}
	return segments
}
