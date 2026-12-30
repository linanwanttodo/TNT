// 候选文件列举：供 AST/结构化搜索使用，按后端决定用 rg 或内置遍历。
// 来源：core/tools/nativeSearch/astListing.ts
package nativesearch

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
)

// DeniedGlobsProvider 由引擎接线注入权限策略拒绝的路径 glob
// （07.3/09.1 的引擎服务落盘后接线）；未注入时与 TS 的服务缺失分支一致，没有规则。
var DeniedGlobsProvider func() []string

var globEscapePattern = regexp.MustCompile(`[.+^${}()|[\]\\]`)

// globToRegExp 把简化 glob 转为正则：** 跨目录，* 与 ? 不跨目录。
func globToRegExp(pattern string) *regexp.Regexp {
	segments := strings.Split(pattern, "**")
	for i, segment := range segments {
		escaped := globEscapePattern.ReplaceAllStringFunc(segment, func(match string) string { return "\\" + match })
		escaped = strings.ReplaceAll(escaped, "*", "[^/]*")
		escaped = strings.ReplaceAll(escaped, "?", "[^/]")
		segments[i] = escaped
	}
	return regexp.MustCompile("^" + strings.Join(segments, ".*") + "$")
}

func matchesFilePattern(pattern, relativePath string) bool {
	regex := globToRegExp(pattern)
	if strings.Contains(pattern, "/") {
		return regex.MatchString(relativePath)
	}
	base := relativePath
	if idx := strings.LastIndex(relativePath, "/"); idx != -1 {
		base = relativePath[idx+1:]
	}
	return regex.MatchString(base) || regex.MatchString(relativePath)
}

// deniedGlobs 收集权限策略的路径拒绝规则：被拒绝读取的文件不应被搜索列出。
// 没有引擎服务（裸单测）时没有规则，异常也被吞掉。
func deniedGlobs() (patterns []string) {
	if DeniedGlobsProvider == nil {
		return nil
	}
	defer func() { _ = recover() }()
	return DeniedGlobsProvider()
}

var reSplitDirs = regexp.MustCompile(`[\\/]+`)

// defaultSearchExcludes 是搜索默认排除的目录（node_modules 与 .git）。
func defaultSearchExcludes(searchPath string, filePattern ...string) []string {
	hasNodeModules := false
	hasGit := false
	for _, segment := range reSplitDirs.Split(searchPath, -1) {
		if segment == "node_modules" {
			hasNodeModules = true
		}
		if segment == ".git" {
			hasGit = true
		}
	}
	pattern := ""
	if len(filePattern) > 0 {
		pattern = filePattern[0]
	}
	excludes := make([]string, 0)
	if !hasNodeModules && !strings.Contains(pattern, "node_modules") {
		excludes = append(excludes, "**/node_modules/**")
	}
	if !hasGit {
		excludes = append(excludes, "**/.git/**")
	}
	return excludes
}

// ListCandidateFiles 返回候选文件列表及是否因超限截断。
func ListCandidateFiles(root string, globs []string, filePattern string, limit int, workspaceRoot string) ([]string, bool, error) {
	patterns := deniedGlobs()
	if os.Getenv("TNT_SEARCH_BACKEND") == "rg" {
		args := []string{"--files"}
		for _, glob := range globs {
			args = append(args, "--glob", glob)
		}
		for _, denied := range patterns {
			args = append(args, "--glob", "!"+denied)
		}
		args = append(args, ".")
		cmd := exec.Command("rg", args...)
		cmd.Dir = root
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		err := cmd.Run()
		listed := stdout.String()
		if err != nil {
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 || strings.TrimSpace(listed) != "" {
				return nil, false, err
			}
			listed = ""
		}
		files := make([]string, 0)
		for _, line := range strings.Split(listed, "\n") {
			// Windows 的 rg 输出 ".\src\twice.ts"：先统一分隔符，再去掉 "./"。
			normalized := strings.ReplaceAll(line, "\\", "/")
			normalized = strings.TrimPrefix(normalized, "./")
			if normalized != "" {
				files = append(files, normalized)
			}
		}
		if filePattern != "" {
			filtered := make([]string, 0, len(files))
			for _, file := range files {
				if matchesFilePattern(filePattern, file) {
					filtered = append(filtered, file)
				}
			}
			files = filtered
		}
		sort.Strings(files)
		truncated := len(files) > limit
		if truncated {
			files = files[:limit]
		}
		return files, truncated, nil
	}

	respect := true
	walked := WalkFiles(WalkOptions{
		Root:               root,
		WorkspaceRoot:      workspaceRoot,
		IncludeGlobs:       globs,
		ExcludeGlobs:       defaultSearchExcludes(root),
		DeniedGlobs:        patterns,
		IncludeHiddenFiles: true,
		RespectIgnoreFiles: &respect,
	})
	files := make([]string, 0, len(walked))
	for _, file := range walked {
		files = append(files, file.Relative)
	}
	if filePattern != "" {
		filtered := make([]string, 0, len(files))
		for _, file := range files {
			if matchesFilePattern(filePattern, file) {
				filtered = append(filtered, file)
			}
		}
		files = filtered
	}
	sort.Strings(files)
	truncated := len(files) > limit
	if truncated {
		files = files[:limit]
	}
	return files, truncated, nil
}
