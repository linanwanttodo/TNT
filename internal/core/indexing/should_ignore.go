// 判断单个文件 URI 是否被默认/全局/各级目录忽略规则排除。
// 来源：core/indexing/shouldIgnore.ts
package indexing

import (
	"context"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ShouldIgnore 沿目录树向上检查每一级忽略规则，并跳过符号链接。
func ShouldIgnore(ctx context.Context, fileURI string, ide core.IDE, rootDirCandidates ...string) (bool, error) {
	rootDirURIs := rootDirCandidates
	if len(rootDirURIs) == 0 {
		var err error
		rootDirURIs, err = ide.GetWorkspaceDirs(ctx)
		if err != nil {
			return false, err
		}
	}
	result, err := util.FindURIInDirs(fileURI, rootDirURIs)
	if err != nil {
		return false, err
	}
	if result.FoundInDir == nil {
		return true, nil
	}
	rootDir := *result.FoundInDir
	uri := result.URI

	defaultAndGlobalIgnores := NewIgnore().AddIgnore(DefaultIgnoreFileAndDir).Add(GetGlobalTntIgArray())

	currentDir := uri
	directParent := true
	fileType := core.FileTypeFile
	for currentDir != rootDir {
		parts := strings.Split(currentDir, "/")
		parts = parts[:len(parts)-1]
		currentDir = strings.Join(parts, "/")

		dirEntries, listErr := ide.ListDir(ctx, currentDir)
		if listErr != nil {
			dirEntries = [][2]any{}
		}

		if directParent {
			directParent = false
			baseName := util.GetURIPathBasename(fileURI)
			for _, entry := range dirEntries {
				if entryName(entry) == baseName {
					fileType = entryFileType(entry)
					if fileType == core.FileTypeSymbolicLink {
						return true, nil
					}
					break
				}
			}
		}

		ignoreContext := getIgnoreContext(ctx, currentDir, dirEntries, ide, defaultAndGlobalIgnores)

		relativePath := ""
		if len(uri) > len(currentDir)+1 {
			relativePath = uri[len(currentDir)+1:]
		}
		if fileType == core.FileTypeDirectory {
			relativePath += "/"
		}
		if ignoreContext.Ignores(relativePath) {
			return true, nil
		}
	}
	return false, nil
}
