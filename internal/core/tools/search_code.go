// Search 工具：用原生 grep 或 ripgrep/grep/findstr 后端搜索代码，按路径行号排序、
// 限制条数与字符预算、长行丢弃时明确说明并可落盘完整结果。
// 来源：core/tools/searchCode.ts
package tools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/tools/nativesearch"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DefaultSearchExcludes 与 SortSearchLines 供其它模块复用（对应 TS re-export）。
func defaultSearchExcludes(searchPath, filePattern string) []string {
	return DefaultSearchExcludes(searchPath, filePattern)
}

func sortSearchLines(lines []string) []string {
	return SortSearchLines(lines)
}

type searchResult struct {
	stdout string
	stderr string
}

var searchExecHook func(ctx context.Context, program string, args []string, cwd string) (searchResult, int, error)

func runSearchProgram(ctx context.Context, program string, args []string, cwd string) (searchResult, int, error) {
	if searchExecHook != nil {
		return searchExecHook(ctx, program, args, cwd)
	}
	cmd := exec.CommandContext(ctx, program, args...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exitCode := 0
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		exitCode = exitErr.ExitCode()
		err = nil
	}
	return searchResult{stdout: stdout.String(), stderr: stderr.String()}, exitCode, err
}

func findUpFile(start, name string) string {
	dir := start
	for {
		candidate := filepath.Join(dir, name)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func getGitignorePatterns() []string {
	gitIgnorePath := findUpFile(workspaceRoot(), ".gitignore")
	if gitIgnorePath == "" {
		return nil
	}
	content, err := os.ReadFile(gitIgnorePath)
	if err != nil {
		return nil
	}
	patterns := []string{}
	for _, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") || line == "" || strings.HasPrefix(line, "!") {
			continue
		}
		patterns = append(patterns, line)
	}
	return patterns
}

var (
	ripgrepProbeMu     sync.Mutex
	ripgrepProbeResult *bool
)

// CheckIfRipgrepIsInstalled 探测 rg 是否可用，结果缓存到进程结束。
func CheckIfRipgrepIsInstalled() bool {
	ripgrepProbeMu.Lock()
	defer ripgrepProbeMu.Unlock()
	if ripgrepProbeResult != nil {
		return *ripgrepProbeResult
	}
	result := false
	if _, code, err := runSearchProgram(context.Background(), "rg", []string{"--version"}, ""); err == nil && code == 0 {
		result = true
	}
	ripgrepProbeResult = &result
	return result
}

// ResetRipgrepProbeCache 清除 rg 探测缓存（测试用）。
func ResetRipgrepProbeCache() {
	ripgrepProbeMu.Lock()
	ripgrepProbeResult = nil
	ripgrepProbeMu.Unlock()
}

func useSpawnedSearchBackend() bool {
	return os.Getenv("TNT_SEARCH_BACKEND") == "rg"
}

func deniedSearchGlobs() []string {
	defer func() { recover() }()
	services, ok := engine.TryEngineServices(context.Background())
	if !ok || services.ToolPermissions == nil {
		return []string{}
	}
	state := services.ToolPermissions.GetState()
	if typed, ok := state.Permissions.(permissions.ToolPermissions); ok {
		return permissions.PolicySearchIgnorePatterns(typed)
	}
	return []string{}
}

func runSearchBackend(ctx context.Context, pattern, searchPath, filePattern string) (searchResult, error) {
	denied := deniedSearchGlobs()
	if !useSpawnedSearchBackend() {
		matches, err := nativesearch.GrepFiles(nativesearch.NativeGrepOptions{
			Root:          searchPath,
			WorkspaceRoot: workspaceRoot(),
			Pattern:       pattern,
			FilePattern:   filePattern,
			ExcludeGlobs:  DefaultSearchExcludes(searchPath, filePattern),
			DeniedGlobs:   denied,
			Signal:        ctx,
		})
		if err == nil {
			return searchResult{stdout: strings.Join(matches, "\n"), stderr: ""}, nil
		}
		var invalid *nativesearch.InvalidSearchPatternError
		if errors.As(err, &invalid) {
			return searchResult{}, err
		}
		// 原生搜索无法处理的输入回退到外部程序，而不是让工具调用失败。
	}
	if CheckIfRipgrepIsInstalled() {
		return searchWithRipgrep(ctx, pattern, searchPath, filePattern, denied)
	}
	return searchWithGrepOrFindstr(ctx, pattern, searchPath, filePattern, denied)
}

func searchWithRipgrep(ctx context.Context, pattern, searchPath, filePattern string, deniedGlobs []string) (searchResult, error) {
	args := []string{"--line-number", "--with-filename", "--color", "never"}
	for _, denied := range deniedGlobs {
		args = append(args, "--glob", "!"+denied)
	}
	for _, excluded := range DefaultSearchExcludes(searchPath, filePattern) {
		args = append(args, "--glob", "!"+excluded)
	}
	if filePattern != "" {
		args = append(args, "--glob", filePattern)
	}
	ignorePatterns := getGitignorePatterns()
	withIgnores := append([]string(nil), args...)
	for _, ignorePattern := range ignorePatterns {
		withIgnores = append(withIgnores, "--glob", "!"+ignorePattern)
	}
	withIgnores = append(withIgnores, "--", pattern, searchPath)

	result, code, err := runSearchProgram(ctx, "rg", withIgnores, searchPath)
	if err == nil && code <= 1 {
		return result, nil
	}
	// rg 退出码 1 表示无匹配；仅当忽略列表导致失败且不是无匹配时去掉忽略列表重试。
	if len(ignorePatterns) == 0 || code == 1 {
		if code == 1 {
			return result, nil
		}
		return result, err
	}
	fallbackArgs := append(append([]string(nil), args...), "--", pattern, searchPath)
	retry, retryCode, retryErr := runSearchProgram(ctx, "rg", fallbackArgs, searchPath)
	if retryErr == nil && retryCode <= 1 {
		warning := fmt.Sprintf("searched without the %d .gitignore line(s) as filters: ripgrep rejected at least one of them, so ignored paths may appear in these results", len(ignorePatterns))
		parts := []string{warning}
		if retry.stderr != "" {
			parts = append(parts, retry.stderr)
		}
		retry.stderr = strings.Join(parts, "\n")
		return retry, nil
	}
	return retry, retryErr
}

func searchWithGrepOrFindstr(ctx context.Context, pattern, searchPath, filePattern string, deniedGlobs []string) (searchResult, error) {
	if runtime.GOOS == "windows" {
		fileSpec := filePattern
		if fileSpec == "" {
			fileSpec = "*"
		}
		result, code, err := runSearchProgram(ctx, "findstr", []string{"/S", "/N", "/P", "/R", pattern, fileSpec}, searchPath)
		if err == nil && code == 0 {
			return result, nil
		}
		return result, err
	}
	args := []string{"-R", "-n", "-H", "-I"}
	for _, excluded := range DefaultSearchExcludes(searchPath, filePattern) {
		parts := strings.Split(excluded, "/")
		if len(parts) > 1 {
			args = append(args, "--exclude-dir="+parts[1])
		}
	}
	for _, ignorePattern := range getGitignorePatterns() {
		args = append(args, "--exclude="+ignorePattern, "--exclude-dir="+ignorePattern)
	}
	for _, denied := range deniedGlobs {
		args = append(args, "--exclude="+denied)
	}
	if filePattern != "" {
		args = append(args, "--include="+filePattern)
	}
	args = append(args, "--", pattern, ".")
	result, code, err := runSearchProgram(ctx, "grep", args, searchPath)
	if err == nil && code <= 1 {
		return result, nil
	}
	return result, err
}

const (
	defaultSearchMaxResults     = 100
	defaultSearchMaxResultChars = 1000
	maxSearchHeadLimit          = 500
)

func getSearchMaxResults() int {
	return util.ParseEnvNumber(os.Getenv("TNT_SEARCH_CODE_MAX_RESULTS"), defaultSearchMaxResults)
}

func resolveSearchMaxResults(requested any) int {
	value := 0.0
	switch v := requested.(type) {
	case float64:
		value = v
	case int:
		value = float64(v)
	case int64:
		value = float64(v)
	default:
		return getSearchMaxResults()
	}
	if value <= 0 {
		return getSearchMaxResults()
	}
	return min(int(value), maxSearchHeadLimit)
}

func getSearchMaxResultChars() int {
	return util.ParseEnvNumber(os.Getenv("TNT_SEARCH_CODE_MAX_RESULT_CHARS"), defaultSearchMaxResultChars)
}

// sshSearchIde 是远程 IDE 搜索端口（core/ssh 尚未落盘，通过 hook 注入）。
var sshSearchIde func() any

func runRemoteSearch(args map[string]any, ide any) (string, error) {
	searcher, ok := ide.(interface {
		SearchText(ctx context.Context, pattern string, baseDir, filePattern string, maxResults int) (string, error)
	})
	if !ok {
		return "", errors.New("remote search is unavailable")
	}
	pattern, _ := args["pattern"].(string)
	filePattern, _ := args["file_pattern"].(string)
	searchPath, _ := args["path"].(string)
	maxResults := resolveSearchMaxResults(args["head_limit"])
	stdout, err := searcher.SearchText(context.Background(), pattern, searchPath, filePattern, maxResults)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(stdout) == "" {
		return noMatchesMessage(pattern, filePattern), nil
	}
	lines := []string{}
	for _, line := range strings.Split(stdout, "\n") {
		if len(line) > 0 {
			lines = append(lines, line)
		}
	}
	sorted := SortSearchLines(lines)
	if len(sorted) > maxResults {
		sorted = sorted[:maxResults]
	}
	return headerForSearch(pattern, filePattern) + strings.Join(sorted, "\n"), nil
}

func noMatchesMessage(pattern, filePattern string) string {
	if filePattern != "" {
		return fmt.Sprintf("No matches found for pattern %q in files matching %q.", pattern, filePattern)
	}
	return fmt.Sprintf("No matches found for pattern %q.", pattern)
}

func headerForSearch(pattern, filePattern string) string {
	if filePattern != "" {
		return fmt.Sprintf("Search results for pattern %q in files matching %q:\n\n", pattern, filePattern)
	}
	return fmt.Sprintf("Search results for pattern %q:\n\n", pattern)
}

// searchCodeTool 是 Search 工具。
var searchCodeTool = Tool{
	Name:        "Search",
	DisplayName: "Search",
	Description: fmt.Sprintf(`Search the codebase using ripgrep (rg) for a specific pattern.
Returns at most %d lines by default, overridable with head_limit, sorted by path and line number, and drops any match line longer than %d characters - when it drops something, the result says so rather than claiming there were no matches, and the full match list is saved to a file whose path the result names. node_modules and .git are excluded unless the path or file_pattern names them. It searches the content of files, not their names: file names in one directory come from List, and a name lookup across the tree from Bash.`, defaultSearchMaxResults, defaultSearchMaxResultChars),
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"pattern"},
		Properties: map[string]ParameterSchema{
			"pattern": {Type: "string", Description: "The search pattern to look for"},
			"path":    {Type: "string", Description: "The path to search in (defaults to current directory)"},
			"file_pattern": {
				Type:        "string",
				Description: "Optional file pattern to filter results (e.g., '*.ts')",
			},
			"head_limit": {
				Type:        "number",
				Description: fmt.Sprintf("Maximum number of result lines to return (default %d, ceiling %d)", defaultSearchMaxResults, maxSearchHeadLimit),
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	// 搜索会读取模式命中的任何文件，包括项目外路径；离开工作区的目标仍需人工批准。
	EvaluateToolCallPolicy: func(basePolicy any, parsedArgs map[string]any) any {
		if basePolicy == "disabled" {
			return basePolicy
		}
		target := workspaceRoot()
		if named, ok := parsedArgs["path"].(string); ok && strings.TrimSpace(named) != "" {
			target = named
		}
		if isWithinWorkspace(target, "") {
			return basePolicy
		}
		return "allowedWithPermission"
	},
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		pattern, _ := args["pattern"].(string)
		if pattern == "" {
			return PreprocessToolCallResult{}, errors.New(formatToolError(
				"pattern is required",
				"there is nothing to search for",
				"pass the text or regular expression as pattern",
			))
		}
		truncated := pattern
		if len(truncated) > 50 {
			truncated = truncated[:50] + "..."
		}
		return PreprocessToolCallResult{
			Args:    args,
			Preview: []ToolCallPreview{{Type: "text", Content: fmt.Sprintf("Will search for: %q", truncated)}},
		}, nil
	},
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		ctx := ctxSignal(runCtx)
		if err := ThrowIfAborted(ctx); err != nil {
			return nil, err
		}
		pattern, _ := args["pattern"].(string)
		if pattern == "" {
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
				"pattern is required",
				"there is nothing to search for",
				"pass the text or regular expression as pattern",
			))
		}
		if sshSearchIde != nil {
			if ide := sshSearchIde(); ide != nil {
				return runRemoteSearch(args, ide)
			}
		}
		filePattern, _ := args["file_pattern"].(string)
		relPath, _ := args["path"].(string)
		if relPath == "" {
			relPath = "."
		}
		searchPath := relPath
		if !filepath.IsAbs(searchPath) {
			searchPath = filepath.Join(workspaceRoot(), relPath)
		}
		searchPath = filepath.Clean(searchPath)
		if _, err := os.Stat(searchPath); err != nil {
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
				"path does not exist: "+searchPath,
				"there is nothing at that path to search",
				"check the path, or omit it to search the workspace root",
			))
		}

		result, searchErr := runSearchBackend(ctx, pattern, searchPath, filePattern)
		if searchErr != nil {
			if exitErr, ok := searchErr.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
				return noMatchesMessage(pattern, filePattern), nil
			}
			detail := strings.TrimSpace(result.stderr)
			if detail == "" {
				detail = searchErr.Error()
			}
			return nil, errors.New(formatToolError(
				fmt.Sprintf("search for %q could not run", pattern),
				detail,
				"if the pattern is a regular expression, check its syntax; otherwise narrow the path and retry",
			))
		}
		warning := ""
		if result.stderr != "" {
			warning = "Warning during search: " + result.stderr + "\n\n"
		}
		if strings.TrimSpace(result.stdout) == "" {
			return warning + noMatchesMessage(pattern, filePattern), nil
		}

		maxResults := resolveSearchMaxResults(args["head_limit"])
		maxResultChars := getSearchMaxResultChars()
		rawLines := []string{}
		for _, line := range strings.Split(result.stdout, "\n") {
			if len(line) > 0 {
				rawLines = append(rawLines, line)
			}
		}
		matchLines := SortSearchLines(rawLines)
		lines := make([]string, 0, len(matchLines))
		for _, line := range matchLines {
			if len(line) <= maxResultChars {
				lines = append(lines, line)
			}
		}
		droppedLongLines := len(matchLines) - len(lines)
		if len(lines) == 0 {
			spillPath := SpillToolOutput("Search", strings.Join(matchLines, "\n"))
			msg := fmt.Sprintf("%sMatches found for pattern %q", warning, pattern)
			if filePattern != "" {
				msg += fmt.Sprintf(" in files matching %q", filePattern)
			}
			msg += fmt.Sprintf(", but all %d line(s) are longer than the %d-character limit. Narrow the pattern or search a smaller path.", droppedLongLines, maxResultChars)
			if spillPath != nil {
				msg += fmt.Sprintf(" The full matches were saved to %s.", *spillPath)
			}
			return msg, nil
		}

		header := headerForSearch(pattern, filePattern)
		charBudget := max(500, inlineToolResultMaxChars()-len(warning)-len(header)-600)
		limited := []string{}
		usedChars := 0
		for _, line := range lines {
			if len(limited) >= maxResults {
				break
			}
			if len(limited) > 0 && usedChars+len(line)+1 > charBudget {
				break
			}
			limited = append(limited, line)
			usedChars += len(line) + 1
		}
		resultText := strings.Join(limited, "\n")
		notes := []string{}
		if len(limited) < len(lines) {
			notes = append(notes, fmt.Sprintf("showing %d of %d matches", len(limited), len(lines)))
		}
		if droppedLongLines > 0 {
			notes = append(notes, fmt.Sprintf("%d match line(s) over %d characters were not shown", droppedLongLines, maxResultChars))
		}
		if len(notes) > 0 {
			spillPath := SpillToolOutput("Search", strings.Join(matchLines, "\n"))
			if spillPath != nil {
				notes = append(notes, fmt.Sprintf("full match list saved to %s - Read or Search that file for the rest, or narrow the pattern", *spillPath))
			}
		}
		truncationMessage := ""
		if len(notes) > 0 {
			truncationMessage = "\n\n[Results truncated: " + strings.Join(notes, "; ") + "]"
		}
		return warning + header + resultText + truncationMessage, nil
	},
}

var _ = strconv.Itoa
