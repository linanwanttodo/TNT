// 读取工作区与全局的 .prompt / .md 提示文件。
//
// 来源：core/promptFiles/getPromptFiles.ts
package promptfiles

import (
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// GetPromptFilesFromDir 读取目录下所有 .prompt/.md 文件内容；不存在或出错返回空。
func GetPromptFilesFromDir(ctx context.Context, ide core.IDE, dir string) []util.PromptFile {
	exists, err := ide.FileExists(ctx, dir)
	if err != nil || !exists {
		return []util.PromptFile{}
	}
	uris := walkDirURIs(dir)
	results := []util.PromptFile{}
	for _, uri := range uris {
		if !strings.HasSuffix(uri, ".prompt") && !strings.HasSuffix(uri, ".md") {
			continue
		}
		content, err := ide.ReadFile(ctx, uri)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Failed to read prompt file %s: %v\n", uri, err)
			continue
		}
		results = append(results, util.PromptFile{Path: uri, Content: content})
	}
	return results
}

// walkDirURIs 递归列出目录里的文件 URI。
// shortcut: core/indexing/walkDir（batch 03/12）尚未落盘，这里直接走本地文件系统。
func walkDirURIs(dir string) []string {
	rootPath := util.GetCleanURIPath(dir)
	if parsedDir, parseErr := url.Parse(dir); parseErr == nil && parsedDir.Path != "" {
		rootPath = parsedDir.Path
	}
	uris := []string{}
	err := filepath.WalkDir(rootPath, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		relative, relErr := filepath.Rel(rootPath, path)
		if relErr != nil {
			return nil
		}
		uri := util.JoinPathsToURI(dir, strings.Split(filepath.ToSlash(relative), "/")...)
		uris = append(uris, uri)
		return nil
	})
	if err != nil {
		return []string{}
	}
	return uris
}

// GetAllPromptFiles 汇总工作区与全局的提示文件内容。
func GetAllPromptFiles(ctx context.Context, ide core.IDE, overridePromptFolder string, checkV1DefaultFolder bool) []util.PromptFile {
	workspaceDirs, err := ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return []util.PromptFile{}
	}
	dirsToCheck := []string{DEFAULT_PROMPTS_FOLDER_V2, DEFAULT_RULES_FOLDER}
	if checkV1DefaultFolder {
		dirsToCheck = append(dirsToCheck, DEFAULT_PROMPTS_FOLDER_V1)
	}
	if overridePromptFolder != "" {
		dirsToCheck = []string{overridePromptFolder}
	}

	promptFiles := []util.PromptFile{}
	for _, dir := range workspaceDirs {
		for _, sub := range dirsToCheck {
			promptFiles = append(promptFiles, GetPromptFilesFromDir(ctx, ide, util.JoinPathsToURI(dir, sub))...)
		}
	}

	promptFiles = append(promptFiles, util.ReadAllGlobalPromptFiles()...)
	promptFiles = append(promptFiles, util.ReadAllGlobalPromptFiles(filepath.Join(util.GetTntGlobalPath(), RULES_DIR_NAME))...)

	result := make([]util.PromptFile, 0, len(promptFiles))
	for _, file := range promptFiles {
		content, err := ide.ReadFile(ctx, file.Path)
		if err != nil {
			continue
		}
		result = append(result, util.PromptFile{Path: file.Path, Content: content})
	}
	return result
}
