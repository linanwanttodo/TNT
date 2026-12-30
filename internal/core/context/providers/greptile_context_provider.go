// Greptile 上下文提供者：把查询发给 Greptile 代码问答 API 并引用返回的源码位置。
//
// 来源：core/context/providers/GreptileContextProvider.ts
package providers

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const greptileQueryURL = "https://api.greptile.com/v2/query"

// GreptileContextProvider 提供 Greptile 查询结果。
type GreptileContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var greptileDescription = core.ContextProviderDescription{
	Title:        "greptile",
	DisplayTitle: "Greptile",
	Description:  "Insert query to Greptile",
	Type:         core.ContextProviderTypeQuery,
}

// NewGreptileContextProvider 创建 greptile 提供者。
func NewGreptileContextProvider(options map[string]any) *GreptileContextProvider {
	return &GreptileContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, greptileDescription),
	}
}

// DeprecationMessage 返回弃用提示。
func (p *GreptileContextProvider) DeprecationMessage() *string {
	message := "The Greptile context provider is now deprecated and will be removed in a later version. Please consider viewing their docs at greptile.com/docs/code-review-bot/auto-resolve-with-mcp for resolving greptile queries."
	return &message
}

func (p *GreptileContextProvider) getGreptileToken() string {
	if token, _ := p.Options["GreptileToken"].(string); token != "" {
		return token
	}
	return os.Getenv("GREPTILE_AUTH_TOKEN")
}

func (p *GreptileContextProvider) getGithubToken() string {
	if token, _ := p.Options["GithubToken"].(string); token != "" {
		return token
	}
	return os.Getenv("GITHUB_TOKEN")
}

// getWorkspaceDir 优先用 IDE 工作区目录，否则回退到当前目录所在 git 仓库根。
func (p *GreptileContextProvider) getWorkspaceDir(ctx context.Context, extras core.ContextProviderExtras) string {
	if extras.IDE != nil {
		workspaceDirs, err := extras.IDE.GetWorkspaceDirs(ctx)
		if err == nil {
			if len(workspaceDirs) > 0 {
				return workspaceDirs[0]
			}
			util.Logger.Warn("extras.ide.getWorkspaceDirs() returned undefined or empty array.")
		} else {
			util.Logger.Warn("Failed to get workspace directories from extras.ide.getWorkspaceDirs():")
		}
	}

	currentDir, err := os.Getwd()
	if err == nil {
		if isGitRepository(currentDir) {
			output, runErr := exec.Command("git", "rev-parse", "--show-toplevel").Output()
			if runErr == nil {
				return strings.TrimSpace(string(output))
			}
		} else {
			util.Logger.Warn("Current directory is not a Git repository: " + currentDir)
		}
	}
	util.Logger.Warn("Failed to get workspace directory using Git commands: ")
	return ""
}

func isGitRepository(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		util.Logger.Warn("Failed to check if directory is a Git repository:")
		return false
	}
	return true
}

func gitSingleLine(absPath string, args ...string) (string, error) {
	fullArgs := append([]string{"-C", absPath}, args...)
	output, err := exec.Command("git", fullArgs...).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}

func getRemoteURL(absPath string) string {
	remote, err := gitSingleLine(absPath, "remote", "get-url", "origin")
	if err != nil {
		util.Logger.Warn("Failed to get remote URL")
		return ""
	}
	return remote
}

func getCurrentBranch(absPath string) string {
	branch, err := gitSingleLine(absPath, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		util.Logger.Warn("Failed to get current branch")
		return "master"
	}
	return branch
}

func extractRepoName(remote string) string {
	switch {
	case strings.HasPrefix(remote, "http://") || strings.HasPrefix(remote, "https://"):
		parts := strings.Split(remote, "/")
		if len(parts) >= 2 {
			last := strings.Replace(parts[len(parts)-1], ".git", "", 1)
			return parts[len(parts)-2] + "/" + last
		}
	case strings.HasPrefix(remote, "git@"):
		parts := strings.Split(remote, ":")
		if len(parts) >= 2 {
			return strings.Replace(parts[1], ".git", "", 1)
		}
	}
	return ""
}

func getRemoteType(remote string) string {
	switch {
	case strings.Contains(remote, "github.com"):
		return "github"
	case strings.Contains(remote, "gitlab.com"):
		return "gitlab"
	case strings.Contains(remote, "azure.com"):
		return "azure"
	}
	return ""
}

type greptileResponse struct {
	Sources []struct {
		Filepath  string `json:"filepath"`
		LineStart int    `json:"linestart"`
		LineEnd   int    `json:"lineend"`
		Summary   string `json:"summary"`
	} `json:"sources"`
}

// GetContextItems 查询 Greptile 并返回每个来源文件的摘要。
func (p *GreptileContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	greptileToken := p.getGreptileToken()
	if greptileToken == "" {
		return nil, errors.New("Greptile token not found.")
	}
	githubToken := p.getGithubToken()
	if githubToken == "" {
		return nil, errors.New("GitHub token not found.")
	}

	absPath := p.getWorkspaceDir(ctx, extras)
	if absPath == "" {
		return nil, errors.New("Failed to determine the workspace directory.")
	}

	remoteURL := getRemoteURL(absPath)
	repoName := extractRepoName(remoteURL)
	branch := getCurrentBranch(absPath)
	remoteType := getRemoteType(remoteURL)
	if remoteType == "" {
		return nil, errors.New("Unable to determine remote type.")
	}

	payload, _ := json.Marshal(map[string]any{
		"messages": []map[string]any{
			{"id": "<string>", "content": query, "role": "user"},
		},
		"repositories": []map[string]any{
			{"remote": remoteType, "branch": branch, "repository": repoName},
		},
		"sessionId": "default-session",
		"stream":    false,
		"genius":    true,
	})
	headers := map[string]string{
		"Authorization":  "Bearer " + greptileToken,
		"X-GitHub-Token": githubToken,
		"Content-Type":   "application/json",
	}

	response, err := doFetch(ctx, extras.Fetch, greptileQueryURL, "POST", headers, payload)
	if err != nil {
		util.Logger.Error(err, "Error getting context items from Greptile:")
		return nil, errors.New("Error getting context items from Greptile")
	}
	rawText := response.Text
	if !response.OK {
		util.Logger.Error(errors.New("HTTP error! status: "+itoaSafe(response.Status)), "Error getting context items from Greptile:")
		return nil, errors.New("Error getting context items from Greptile")
	}

	parsed, err := util.ParseJSONWithLimits[greptileResponse](rawText, util.JsonParseLimits{})
	if err != nil {
		util.Logger.Error(err, "Error getting context items from Greptile:")
		return nil, errors.New("Error getting context items from Greptile")
	}

	items := make([]core.ContextItem, 0, len(parsed.Sources))
	for _, source := range parsed.Sources {
		fileName := ""
		if index := strings.LastIndex(source.Filepath, "/"); index >= 0 {
			fileName = source.Filepath[index+1:]
		}
		if index := strings.LastIndex(fileName, "\\"); index >= 0 {
			fileName = fileName[index+1:]
		}
		items = append(items, core.ContextItem{
			Description: source.Filepath,
			Content: "File: " + source.Filepath + "\nLines: " +
				itoaSafe(source.LineStart) + "-" + itoaSafe(source.LineEnd) +
				"\n\n" + source.Summary,
			Name: fileName,
		})
	}
	return items, nil
}

func itoaSafe(value int) string {
	return strconv.Itoa(value)
}
