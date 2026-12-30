// GitLab 合并请求上下文提供者：按当前分支查找 MR 并把 DiffNote 评论整理为上下文。
//
// 来源：core/context/providers/GitLabMergeRequestContextProvider.ts
package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
)

// gitLabHTTPClient 是访问 GitLab API 的客户端；测试可替换 Transport。
var gitLabHTTPClient = http.DefaultClient

// GitLabMergeRequestContextProvider 提供 GitLab MR 评论。
type GitLabMergeRequestContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var gitLabMRDescription = core.ContextProviderDescription{
	Title:        "gitlab-mr",
	DisplayTitle: "GitLab Merge Request",
	Description:  "Reference comments in a GitLab Merge Request",
	Type:         core.ContextProviderTypeNormal,
}

// NewGitLabMergeRequestContextProvider 创建 gitlab-mr 提供者。
func NewGitLabMergeRequestContextProvider(options map[string]any) *GitLabMergeRequestContextProvider {
	return &GitLabMergeRequestContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, gitLabMRDescription),
	}
}

// DeprecationMessage 返回弃用提示。
func (p *GitLabMergeRequestContextProvider) DeprecationMessage() *string {
	message := "The Gitlab Merge Request context provider is now deprecated and will be removed in a later version. Please consider using the GitLab MCP (https://github.com/linanwanttodo/TNT/docker/mcp-gitlab) instead."
	return &message
}

type gitLabUser struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	State    string `json:"state"`
	Locked   bool   `json:"locked"`
	Avatar   string `json:"avatar_url"`
	WebURL   string `json:"web_url"`
}

type gitLabMergeRequest struct {
	IID         int    `json:"iid"`
	ProjectID   int    `json:"project_id"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

type gitLabLinePosition struct {
	LineCode string `json:"line_code"`
	Type     string `json:"type"`
	OldLine  *int   `json:"old_line"`
	NewLine  int    `json:"new_line"`
}

type gitLabCommentPosition struct {
	NewPath   string `json:"new_path"`
	NewLine   int    `json:"new_line"`
	HeadSHA   string `json:"head_sha"`
	LineRange *struct {
		Start gitLabLinePosition `json:"start"`
		End   gitLabLinePosition `json:"end"`
	} `json:"line_range"`
}

type gitLabComment struct {
	Type       string                 `json:"type"`
	Resolvable bool                   `json:"resolvable"`
	Resolved   bool                   `json:"resolved"`
	Body       string                 `json:"body"`
	CreatedAt  string                 `json:"created_at"`
	Author     gitLabUser             `json:"author"`
	Position   *gitLabCommentPosition `json:"position"`
}

// gitLabHTTPError 记录非 2xx 响应，对应 TS 里的 AxiosError.response 分支。
type gitLabHTTPError struct {
	Status     int
	StatusText string
	Data       []byte
}

func (e *gitLabHTTPError) Error() string {
	return fmt.Sprintf("%d: %s", e.Status, e.StatusText)
}

func workspaceCwd(ctx context.Context, extras core.ContextProviderExtras) (string, error) {
	workspaceDirs, err := extras.IDE.GetWorkspaceDirs(ctx)
	if err != nil {
		return "", err
	}
	if len(workspaceDirs) == 0 {
		return "", errors.New("No workspace directories found")
	}
	workspaceURI := strings.TrimSpace(workspaceDirs[0])
	if strings.HasPrefix(workspaceURI, "file://") {
		return fileURItoLocalPath(workspaceURI)
	}
	return workspaceURI, nil
}

// runGit 以 argv 形式运行 git（不经 shell：分支名、SHA、路径都只是数据）。
func runGit(ctx context.Context, args []string, cwd string) (string, error) {
	command := exec.CommandContext(ctx, "git", args...)
	command.Dir = cwd
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("%v: %s", err, stderr.String())
	}
	return strings.TrimSpace(stdout.String()), nil
}

type gitLabAPI struct {
	baseURL string
	token   string
}

func (p *GitLabMergeRequestContextProvider) getAPI() (*gitLabAPI, error) {
	domain := providerStringOption(p.Options, "domain", "gitlab.com")
	token, _ := p.Options["token"].(string)
	if token == "" {
		return nil, errors.New("GitLab Private Token is required!")
	}
	return &gitLabAPI{
		baseURL: "https://" + domain + "/api/v4",
		token:   token,
	}, nil
}

// get 发起 GET 请求；非 2xx 返回 gitLabHTTPError 以保留响应体。
func (a *gitLabAPI) get(ctx context.Context, path string, params map[string]string) ([]byte, error) {
	target := a.baseURL + path
	if len(params) > 0 {
		values := url.Values{}
		for key, value := range params {
			values.Set(key, value)
		}
		target += "?" + values.Encode()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("PRIVATE-TOKEN", a.token)
	response, err := gitLabHTTPClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, &gitLabHTTPError{
			Status:     response.StatusCode,
			StatusText: response.Status,
			Data:       payload,
		}
	}
	return payload, nil
}

type remoteBranchInfo struct {
	branch  string
	project string
}

func (p *GitLabMergeRequestContextProvider) getRemoteBranchInfo(ctx context.Context, extras core.ContextProviderExtras) (remoteBranchInfo, error) {
	cwd, err := workspaceCwd(ctx, extras)
	if err != nil {
		return remoteBranchInfo{}, err
	}

	branchName, err := runGit(ctx, []string{"branch", "--show-current"}, cwd)
	if err != nil {
		return remoteBranchInfo{}, err
	}
	if branchName == "" {
		return remoteBranchInfo{}, errors.New("Not on a branch; cannot resolve a GitLab merge request.")
	}

	branchRemote, err := runGit(ctx, []string{"config", "--get", "branch." + branchName + ".remote"}, cwd)
	if err != nil {
		return remoteBranchInfo{}, err
	}

	branchInfo, err := runGit(ctx, []string{"branch", "-vv"}, cwd)
	if err != nil {
		return remoteBranchInfo{}, err
	}
	currentBranchInfo := ""
	for _, line := range strings.Split(branchInfo, "\n") {
		if strings.HasPrefix(line, "*") {
			currentBranchInfo = line
			break
		}
	}

	remoteBranch := ""
	remoteBranchPattern := regexp.MustCompile(`\[` + regexp.QuoteMeta(branchRemote) + `/([^\]]+)\]`)
	if match := remoteBranchPattern.FindStringSubmatch(currentBranchInfo); match != nil {
		remoteBranch = match[1]
	}

	remoteURL, err := runGit(ctx, []string{"remote", "get-url", "--", branchRemote}, cwd)
	if err != nil {
		return remoteBranchInfo{}, err
	}

	project := ""
	if strings.Contains(remoteURL, "http") {
		parsed, err := url.Parse(remoteURL)
		if err != nil {
			return remoteBranchInfo{}, err
		}
		projectPath := strings.TrimPrefix(parsed.Path, "/")
		if index := strings.Index(projectPath, ".git"); index >= 0 {
			projectPath = projectPath[:index]
		}
		project = projectPath
	} else {
		// ssh：git@host:group/project.git
		if index := strings.Index(remoteURL, ":"); index >= 0 {
			projectPath := remoteURL[index+1:]
			if end := strings.LastIndex(projectPath, ".git"); end >= 0 {
				projectPath = projectPath[:end]
			}
			project = projectPath
		}
	}

	return remoteBranchInfo{branch: remoteBranch, project: project}, nil
}

// GetContextItems 查询当前分支的 opened MR 与 DiffNote 评论。
func (p *GitLabMergeRequestContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	info, err := p.getRemoteBranchInfo(ctx, extras)
	if err != nil {
		return nil, err
	}
	api, err := p.getAPI()
	if err != nil {
		return nil, err
	}

	result := []core.ContextItem{}
	filterComments := providerBoolOption(p.Options, "filterComments", false)

	payload, err := api.get(ctx, "/projects/"+url.PathEscape(info.project)+"/merge_requests", map[string]string{
		"source_branch": info.branch,
		"state":         "opened",
	})
	var mergeRequests []gitLabMergeRequest
	apiErr := err
	if apiErr == nil {
		apiErr = json.Unmarshal(payload, &mergeRequests)
	}
	if apiErr != nil {
		content := "# GitLab Merge Request\n\nError getting merge request. "
		content += formatGitLabError(apiErr)
		result = append(result, core.ContextItem{
			Name:        "GitLab Merge Request",
			Content:     content,
			Description: "Error getting the Merge Request for this branch.",
		})
		return result, nil
	}

	cwd, err := workspaceCwd(ctx, extras)
	if err != nil {
		return nil, err
	}

	for _, mergeRequest := range mergeRequests {
		description := mergeRequest.Description
		if description == "" {
			description = "None"
		}
		parts := []string{
			fmt.Sprintf("# GitLab Merge Request\ntitle: \"%s\"\ndescription: \"%s\"", mergeRequest.Title, description),
			"## Comments",
		}

		notesPayload, err := api.get(ctx, fmt.Sprintf("/projects/%d/merge_requests/%d/notes", mergeRequest.ProjectID, mergeRequest.IID), map[string]string{
			"sort":     "asc",
			"order_by": "created_at",
		})
		if err != nil {
			content := "# GitLab Merge Request\n\nError getting merge request. " + formatGitLabError(err)
			result = append(result, core.ContextItem{
				Name:        "GitLab Merge Request",
				Content:     content,
				Description: "Error getting the Merge Request for this branch.",
			})
			continue
		}
		var comments []gitLabComment
		if err := json.Unmarshal(notesPayload, &comments); err != nil {
			content := "# GitLab Merge Request\n\nError getting merge request. " + formatGitLabError(err)
			result = append(result, core.ContextItem{
				Name:        "GitLab Merge Request",
				Content:     content,
				Description: "Error getting the Merge Request for this branch.",
			})
			continue
		}

		locations := map[string][]gitLabComment{}
		locationOrder := []string{}
		for _, comment := range comments {
			if comment.Type != "DiffNote" {
				continue
			}
			filename := "general"
			if comment.Position != nil && comment.Position.NewPath != "" {
				filename = comment.Position.NewPath
			}
			if _, exists := locations[filename]; !exists {
				locationOrder = append(locationOrder, filename)
			}
			locations[filename] = append(locations[filename], comment)
		}

		if len(extras.SelectedCode) > 0 && filterComments {
			kept := locationOrder[:0]
			for _, filename := range locationOrder {
				if filename == "general" {
					kept = append(kept, filename)
					continue
				}
				matched := false
				for _, selection := range extras.SelectedCode {
					if strings.HasSuffix(selection.Filepath, filename) {
						matched = true
						break
					}
				}
				if matched {
					kept = append(kept, filename)
				}
			}
			for _, filename := range locationOrder {
				if !containsString(kept, filename) {
					delete(locations, filename)
				}
			}
			locationOrder = kept
		}

		for _, filename := range locationOrder {
			locationComments := locations[filename]
			if filename != "general" {
				parts = append(parts, "### File "+filename)
				sort.SliceStable(locationComments, func(i, j int) bool {
					return commentNewLine(locationComments[i]) < commentNewLine(locationComments[j])
				})
			} else {
				parts = append(parts, "### General")
			}
			for _, comment := range locationComments {
				parts = append(parts, formatGitLabComment(ctx, comment, cwd))
			}
		}

		result = append(result, core.ContextItem{
			Name:        mergeRequest.Title,
			Content:     strings.Join(parts, "\n\n"),
			Description: "Comments from the Merge Request for this branch.",
		})
	}

	return result, nil
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func commentNewLine(comment gitLabComment) int {
	if comment.Position == nil {
		return 0
	}
	return comment.Position.NewLine
}

func formatGitLabComment(ctx context.Context, comment gitLabComment, cwd string) string {
	commentLabel := "Comment"
	if strings.Contains(comment.Body, "```suggestion") {
		commentLabel = "Code Suggestion"
	}
	resolved := "No"
	if comment.Resolved {
		resolved = "Yes"
	}
	result := fmt.Sprintf("#### %s\nauthor: \"%s\"\ndate: \"%s\"\nresolved: %s", commentLabel, comment.Author.Name, comment.CreatedAt, resolved)

	if comment.Position != nil && comment.Position.NewLine != 0 {
		result += fmt.Sprintf("\nline: %d", comment.Position.NewLine)
		if comment.Position.HeadSHA != "" {
			sourceLines := []string{}
			output, err := runGit(ctx, []string{
				"show",
				"--end-of-options",
				comment.Position.HeadSHA + ":" + comment.Position.NewPath,
			}, cwd)
			if err == nil {
				sourceLines = strings.Split(output, "\n")
			}
			if comment.Position.NewLine <= len(sourceLines) {
				if line := sourceLines[comment.Position.NewLine-1]; line != "" {
					result += "\nsource: `" + line + "`"
				}
			}
		}
	}
	result += "\n\n" + comment.Body
	return result
}

// formatGitLabError 把 API 错误整理成 TS 里 ex.response / ex.request / 未知错误的文案。
func formatGitLabError(err error) string {
	var httpErr *gitLabHTTPError
	if errors.As(err, &httpErr) {
		if len(httpErr.Data) > 0 {
			var decoded map[string]any
			if json.Unmarshal(httpErr.Data, &decoded) == nil {
				if message, ok := decoded["message"]; ok {
					if text, ok := message.(string); ok {
						return "GitLab Error: " + text
					}
					encoded, _ := json.Marshal(message)
					return "GitLab Error: " + string(encoded)
				}
			}
			return "GitLab Error: " + strings.TrimSpace(string(httpErr.Data))
		}
		return fmt.Sprintf("GitLab Error: %d: %s", httpErr.Status, httpErr.StatusText)
	}
	if err != nil {
		return "GitLab Request Error " + err.Error()
	}
	return "Unknown error: unknown"
}
