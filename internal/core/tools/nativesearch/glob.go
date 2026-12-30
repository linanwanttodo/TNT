// 原生 glob 文件列举：不启动 ripgrep，复用 WalkFiles。
// 来源：core/tools/nativeSearch/glob.ts
package nativesearch

import (
	"context"
	"strings"
)

// NativeGlobOptions 是原生 glob 列举选项。
type NativeGlobOptions struct {
	Root          string
	WorkspaceRoot string
	Pattern       string
	ExcludeGlobs  []string
	DeniedGlobs   []string
	Signal        context.Context
}

func namesHiddenPath(pattern string) bool {
	normalized := strings.ReplaceAll(pattern, "\\", "/")
	normalized = strings.TrimPrefix(normalized, "./")
	for _, segment := range strings.Split(normalized, "/") {
		if strings.HasPrefix(segment, ".") {
			return true
		}
	}
	return false
}

// GlobFiles 列出匹配 glob 的文件。隐藏文件始终可选（像 rg --glob 一样，
// 模式点名隐藏文件时应能找到），隐藏目录只有在模式点名时才进入。
func GlobFiles(options NativeGlobOptions) []WalkedFile {
	respect := true
	return WalkFiles(WalkOptions{
		Root:               options.Root,
		WorkspaceRoot:      options.WorkspaceRoot,
		IncludeGlobs:       []string{options.Pattern},
		ExcludeGlobs:       options.ExcludeGlobs,
		DeniedGlobs:        options.DeniedGlobs,
		IncludeHiddenFiles: true,
		IncludeHiddenDirs:  namesHiddenPath(options.Pattern),
		RespectIgnoreFiles: &respect,
		Signal:             options.Signal,
	})
}
