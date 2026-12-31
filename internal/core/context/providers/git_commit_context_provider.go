// Git 提交上下文提供者：按引用取某个提交的 show 输出，或最近若干次提交的日志。
//
// 来源：core/context/providers/GitCommitContextProvider.ts
package providers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
)

// GitCommitContextProvider 提供 git 提交信息。
type GitCommitContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var gitCommitDescription = core.ContextProviderDescription{
	Title:        "commit",
	DisplayTitle: "Commits",
	Description:  "Type to search",
	Type:         core.ContextProviderTypeSubmenu,
}

// NewGitCommitContextProvider 创建 commit 提供者。
func NewGitCommitContextProvider(options map[string]any) *GitCommitContextProvider {
	return &GitCommitContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, gitCommitDescription),
	}
}

// DeprecationMessage 返回弃用提示。
func (p *GitCommitContextProvider) DeprecationMessage() *string {
	message := "The git commits context provider is now deprecated and may be removed in a later version. Please consider using the Git MCP (https://github.com/linanwanttodo/TNT/docker/mcp-git) instead."
	return &message
}

// runGitCommand 以 argv 形式运行 git（不经 shell，路径与分支名不会被重新解析）。
func runGitCommand(args []string, cwd string) (string, error) {
	command := exec.Command("git", args...)
	command.Dir = cwd
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("Git command failed: %s", stderr.String())
	}
	return stdout.String(), nil
}

// fileURItoLocalPath 把 file:// URI 转成本地路径（对应 fileURLToPath）。
func fileURItoLocalPath(uri string) (string, error) {
	// Windows 调用方常用 file://C:\... 拼接 URI，反斜杠会干扰 URL 解析。
	normalized := strings.ReplaceAll(uri, "\\", "/")
	parsed, err := url.Parse(normalized)
	if err != nil {
		return "", err
	}
	if parsed.Scheme == "" {
		return uri, nil
	}
	if parsed.Scheme != "file" {
		return "", fmt.Errorf("The URL must use the file: protocol: %s", uri)
	}
	path := parsed.Path
	if unescaped, err := url.PathUnescape(path); err == nil {
		path = unescaped
	}
	// file://C:/... 的 host 实际是盘符。
	if len(parsed.Host) == 2 && parsed.Host[1] == ':' {
		return filepath.FromSlash(parsed.Host + path), nil
	}
	if runtime.GOOS == "windows" {
		trimmed := strings.TrimPrefix(path, "/")
		if len(trimmed) >= 2 && trimmed[1] == ':' {
			return filepath.FromSlash(trimmed), nil
		}
	}
	return path, nil
}

// commitDepthOption 读取数值选项；字符串等非数值类型报错，与 TS 的 typeof 检查一致。
func commitDepthOption(options map[string]any, key string, fallback int) (int, error) {
	value, exists := options[key]
	if !exists || value == nil {
		return fallback, nil
	}
	switch typed := value.(type) {
	case int:
		return typed, nil
	case int64:
		return int(typed), nil
	case float64:
		return int(typed), nil
	default:
		return 0, errors.New(key + " must be a number")
	}
}

// GetContextItems 按 query 取 log（含 last 时）或单个提交的 show 输出。
func (p *GitCommitContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	lastXCommitsDepth, err := commitDepthOption(p.Options, "LastXCommitsDepth", 10)
	if err != nil {
		return nil, err
	}
	workspaceDirs, err := extras.IDE.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	if len(workspaceDirs) == 0 {
		return []core.ContextItem{}, nil
	}
	topLevelDir, err := fileURItoLocalPath(workspaceDirs[0])
	if err != nil {
		return nil, err
	}

	if strings.Contains(query, "last ") {
		content, err := runGitCommand([]string{
			"--no-pager",
			"log",
			`--pretty=format:"%H,%h,%an,%ae,%ad,%P,%s,%b"`,
			"-p",
			"-n",
			fmt.Sprintf("%d", lastXCommitsDepth),
		}, topLevelDir)
		if err != nil {
			return []core.ContextItem{}, nil
		}
		return []core.ContextItem{{
			Name:        query,
			Description: query,
			Content:     content,
		}}, nil
	}
	content, err := runGitCommand([]string{
		"--no-pager",
		"show",
		`--pretty=format:"%H,%h,%an,%ae,%ad,%P,%s,%b"`,
		query,
	}, topLevelDir)
	if err != nil {
		return []core.ContextItem{}, nil
	}
	return []core.ContextItem{{
		Name:        query,
		Description: "commit " + query,
		Content:     content,
	}}, nil
}

// LoadSubmenuItems 列出最近的提交，并在最前面加一条“最近 N 次提交”。
func (p *GitCommitContextProvider) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	depth, err := commitDepthOption(p.Options, "Depth", 50)
	if err != nil {
		return nil, err
	}
	lastXCommitsDepth, err := commitDepthOption(p.Options, "LastXCommitsDepth", 10)
	if err != nil {
		return nil, err
	}
	workspaceDirs, err := args.IDE.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	if len(workspaceDirs) == 0 {
		return []core.ContextSubmenuItem{}, nil
	}
	topLevelDir, err := fileURItoLocalPath(workspaceDirs[0])
	if err != nil {
		return nil, err
	}

	gitResult, err := runGitCommand([]string{
		"--no-pager",
		"log",
		`--pretty=format:"%H%x00%s"`,
		"-n",
		fmt.Sprintf("%d", depth),
	}, topLevelDir)
	if err != nil {
		// 非 git 仓库或未安装 git：返回空列表（TS 里也只留注释不做 toast）。
		return []core.ContextSubmenuItem{}, nil
	}

	recentCommits := core.ContextSubmenuItem{
		ID:          fmt.Sprintf("last %d commits", lastXCommitsDepth),
		Title:       fmt.Sprintf("last %d commits", lastXCommitsDepth),
		Description: "recent commits",
	}
	items := []core.ContextSubmenuItem{recentCommits}
	for _, line := range strings.Split(strings.TrimSpace(gitResult), "\n") {
		parts := strings.SplitN(line, "\x00", 2)
		hash := strings.ReplaceAll(parts[0], `"`, "")
		message := ""
		if len(parts) > 1 {
			message = strings.ReplaceAll(parts[1], `"`, "")
		}
		items = append(items, core.ContextSubmenuItem{
			ID:          hash,
			Title:       message,
			Description: hash,
		})
	}
	return items, nil
}
