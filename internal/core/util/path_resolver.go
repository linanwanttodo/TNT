// 用户输入路径解析：file URI、绝对路径（含 Windows 盘符/UNC）、`~` 展开与工作区相对路径，
// 并判断解析结果是否真的位于工作区内（含符号链接逃逸检查）。
//
// 来源：core/util/pathResolver.ts
package util

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// ResolvedPath 是解析后的路径信息。
type ResolvedPath struct {
	URI               string `json:"uri"`
	DisplayPath       string `json:"displayPath"`
	IsAbsolute        bool   `json:"isAbsolute"`
	IsWithinWorkspace bool   `json:"isWithinWorkspace"`
}

// realPathWithinWorkspace 解析符号链接后检查 URI 是否仍位于工作区目录内；
// 非本地 URI 无法做 realpath，保留词法判断结果（返回 true）。
func realPathWithinWorkspace(uri, dirURI string) bool {
	realURI, err := filepath.EvalSymlinks(LocalPathOrUriToPath(uri))
	if err != nil {
		return true
	}
	realDir, err := filepath.EvalSymlinks(LocalPathOrUriToPath(dirURI))
	if err != nil {
		return true
	}
	relative, err := filepath.Rel(realDir, realURI)
	if err != nil {
		return true
	}
	return relative == "" ||
		(!strings.HasPrefix(relative, "..") && !filepath.IsAbs(relative))
}

// matchedWorkspaceDir 返回包含该 URI 的第一个工作区目录，找不到返回 nil。
func matchedWorkspaceDir(uri string, dirURIs []string) *string {
	for _, dir := range dirURIs {
		if uriIsWithinDirs(uri, []string{dir}) {
			return &dir
		}
	}
	return nil
}

// isURIWithinWorkspace 同时检查词法归属、文件存在与符号链接后的真实位置。
func isURIWithinWorkspace(ctx context.Context, ide core.IDE, uri string) (bool, error) {
	workspaceDirs, err := ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return false, err
	}
	foundInDir := matchedWorkspaceDir(uri, workspaceDirs)
	if foundInDir == nil {
		return false, nil
	}
	exists, err := ide.FileExists(ctx, uri)
	if err != nil {
		return false, err
	}
	if !exists {
		return false, nil
	}
	return realPathWithinWorkspace(uri, *foundInDir), nil
}

var windowsDrivePattern = regexp.MustCompile(`^[a-zA-Z]:`)

// untildify 展开 `~` 与 `~/...` 为当前用户主目录。
func untildify(input string) string {
	if input == "~" || strings.HasPrefix(input, "~/") || strings.HasPrefix(input, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return input
		}
		if input == "~" {
			return home
		}
		return filepath.Join(home, input[2:])
	}
	return input
}

// ResolveInputPath 解析用户输入的路径；相对路径不在工作区内时返回 nil。
func ResolveInputPath(ctx context.Context, ide core.IDE, inputPath string) (*ResolvedPath, error) {
	trimmedPath := strings.TrimSpace(inputPath)

	// file:// URI：展示路径直接转回本地路径。
	if strings.HasPrefix(trimmedPath, "file://") {
		displayPath := LocalPathOrUriToPath(trimmedPath)
		isWithinWorkspace, err := isURIWithinWorkspace(ctx, ide, trimmedPath)
		if err != nil {
			return nil, err
		}
		return &ResolvedPath{
			URI:               trimmedPath,
			DisplayPath:       displayPath,
			IsAbsolute:        true,
			IsWithinWorkspace: isWithinWorkspace,
		}, nil
	}

	expandedPath := untildify(trimmedPath)

	isAbsolute := filepath.IsAbs(expandedPath) ||
		strings.HasPrefix(expandedPath, "/") ||
		strings.HasPrefix(expandedPath, `\\`) ||
		windowsDrivePattern.MatchString(expandedPath)
	if isAbsolute {
		uri := LocalPathToUri(expandedPath)
		isWithinWorkspace, err := isURIWithinWorkspace(ctx, ide, uri)
		if err != nil {
			return nil, err
		}
		return &ResolvedPath{
			URI:               uri,
			DisplayPath:       expandedPath,
			IsAbsolute:        true,
			IsWithinWorkspace: isWithinWorkspace,
		}, nil
	}

	workspaceURI, err := ResolveRelativePathInDir(ctx, expandedPath, ide)
	if err != nil {
		return nil, err
	}
	if workspaceURI == "" {
		return nil, nil
	}
	workspaceDirs, err := ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	foundInDir := matchedWorkspaceDir(workspaceURI, workspaceDirs)
	isWithinWorkspace := foundInDir != nil && realPathWithinWorkspace(workspaceURI, *foundInDir)
	return &ResolvedPath{
		URI:               workspaceURI,
		DisplayPath:       expandedPath,
		IsAbsolute:        false,
		IsWithinWorkspace: isWithinWorkspace,
	}, nil
}
