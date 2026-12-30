// 响应式仓库名展示：按终端半宽选择「仓库 ⊦ 分支 / 分支 / 仓库」文本。
//
// 来源：extensions/cli/src/ui/components/ResponsiveRepoDisplay.tsx
package components

import (
	"os"
	"regexp"

	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// RepoInfo 是仓库名与分支的解析结果（对应 useTUIChatHooks 的 getRepoInfo）。
type RepoInfo struct {
	RepoName   string
	BranchName string
	FullPath   string
	IsGitRepo  bool
}

var (
	c192HTTPSPrefix = regexp.MustCompile(`^(https|http)://.*?/`)
	c192GitSuffix   = regexp.MustCompile(`\.git$`)
)

// GetRepoInfo 从 remoteUrl（或当前目录的 git 信息）解析仓库名与分支。
func GetRepoInfo(remoteURL string) RepoInfo {
	url := remoteURL
	isGit := utils.IsGitRepo()
	branchName := ""
	if url == "" && isGit {
		if gitURL := utils.GetGitRemoteURL(); gitURL != nil && *gitURL != "" {
			url = *gitURL
		}
	}
	if url == "" {
		cwd, _ := os.Getwd()
		url = cwd
	}
	if isGit {
		if branch := utils.GetGitBranch(); branch != nil {
			branchName = *branch
		}
	}
	cleanURL := c192GitSuffix.ReplaceAllString(url, "")
	cleanURL = c192HTTPSPrefix.ReplaceAllString(cleanURL, "")
	return RepoInfo{
		RepoName:   cleanURL,
		BranchName: branchName,
		FullPath:   url,
		IsGitRepo:  isGit,
	}
}

// GetResponsiveRepoText 按可用宽度选择仓库文本：完整 > 分支 > 仓库 > 空。
func GetResponsiveRepoText(remoteURL string, availableWidth int) string {
	repoInfo := GetRepoInfo(remoteURL)
	if availableWidth <= 0 {
		return ""
	}
	const branchSeparator = " ⊦"
	branchText := repoInfo.BranchName
	repoText := repoInfo.RepoName
	if repoInfo.IsGitRepo && repoInfo.BranchName != "" {
		fullText := repoText + branchSeparator + branchText
		if len(fullText) <= availableWidth {
			return fullText
		}
		if len(branchText) <= availableWidth {
			return branchText
		}
		if len(repoText) <= availableWidth {
			return repoText
		}
	}
	if len(repoText) <= availableWidth {
		return repoText
	}
	return ""
}

// RenderResponsiveRepoDisplay 渲染仓库文本；无内容可显示时返回空串（对应 null）。
func RenderResponsiveRepoDisplay(remoteURL string, columns int) string {
	if columns <= 0 {
		columns = c192DefaultColumns
	}
	availableWidth := columns / 2
	return GetResponsiveRepoText(remoteURL, availableWidth)
}
