// Glob 工具：按名字模式在任意深度找文件，最近的修改时间优先；完整 ripgrep 列举会
// 遵守 .gitignore 并排除 node_modules/.git，返回最多 DEFAULT_GLOB_MAX_RESULTS 个路径。
//
// 来源：core/tools/globFiles.ts
package tools

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/tools/nativesearch"
)

// defaultGlobMaxResults 是一次回答最多携带的路径数；其余以“还有多少”说明。
const defaultGlobMaxResults = 1000

// sshGlobPort 是远程 IDE 的 glob 能力（core/ssh/session.ts 的 getActiveSshIde）。
type sshGlobPort interface {
	GlobFiles(pattern string, baseDir string, maxResults int) ([]string, error)
}

// ActiveSSHIdeHook 返回当前活动的 SSH IDE；未连接远程时为 nil。
var ActiveSSHIdeHook func() sshGlobPort

func globMaxResults() int {
	configured, err := strconv.ParseFloat(strings.TrimSpace(os.Getenv("TNT_GLOB_MAX_RESULTS")), 64)
	if err != nil || configured <= 0 {
		return defaultGlobMaxResults
	}
	return int(configured)
}

// modifiedAgo 返回文件 mtime（毫秒）；中途消失的文件返回 -1，排到最后而不是让整次列举失败。
func modifiedAgo(filePath string) int64 {
	info, err := os.Stat(filePath)
	if err != nil {
		return -1
	}
	return info.ModTime().UnixNano() / int64(1e6)
}

func ripgrepAvailable() bool {
	_, err := exec.LookPath("rg")
	return err == nil
}

func globNeedsPatternError() string {
	return formatToolError(
		i18n.T("tools.globNeedsPattern", nil),
		"an empty pattern would list the whole tree",
		"pass a file name pattern such as '**/*.ts'",
	)
}

// globFilesTool 是 Glob 工具。
var globFilesTool = &Tool{
	Name:        "Glob",
	DisplayName: "Glob",
	Description: fmt.Sprintf(`Find files by name pattern at any depth, newest modified first, using ripgrep's file listing: it honours .gitignore, excludes node_modules and .git unless the pattern or path names them, and never reads file contents. Returns at most %d paths (fewer with head_limit) and says so when it stops, saving the full list to a file whose path the result names - an empty answer means nothing matched, not that the tool gave up. For text inside files use Search; for one directory's entries use List.`, defaultGlobMaxResults),
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"pattern"},
		Properties: map[string]ParameterSchema{
			"pattern": {
				Type:        "string",
				Description: "File name pattern to match, e.g. '**/*.ts' or 'src/**/*.test.tsx'",
			},
			"path": {
				Type:        "string",
				Description: "Directory to search under (defaults to the current working directory)",
			},
			"head_limit": {
				Type:        "number",
				Description: fmt.Sprintf("Maximum number of paths to return (default and ceiling %d)", defaultGlobMaxResults),
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		pattern := ""
		if text, ok := args["pattern"].(string); ok {
			pattern = strings.TrimSpace(text)
		}
		if pattern == "" {
			return PreprocessToolCallResult{}, errors.New(globNeedsPatternError())
		}
		return PreprocessToolCallResult{
			Args: map[string]any{
				"pattern":    pattern,
				"path":       args["path"],
				"head_limit": args["head_limit"],
			},
			Preview: []ToolCallPreview{
				{Type: "text", Content: "Will find files matching " + FormatToolArgument(pattern)},
			},
		}, nil
	},
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		ctx := context.Background()
		var signal context.Context
		if runCtx != nil {
			signal = runCtx.Signal
			if signal != nil {
				ctx = signal
			}
		}
		if err := ThrowIfAborted(ctx); err != nil {
			return nil, err
		}
		pattern, _ := args["pattern"].(string)
		pattern = strings.TrimSpace(pattern)
		if pattern == "" {
			return nil, errors.New(globNeedsPatternError())
		}

		limitFor := func() int {
			if requested, ok := numericValue(args["head_limit"]); ok && requested > 0 {
				asInt := int(math.Floor(requested))
				if asInt > globMaxResults() {
					asInt = globMaxResults()
				}
				return asInt
			}
			return globMaxResults()
		}

		if ActiveSSHIdeHook != nil {
			if sshIde := ActiveSSHIdeHook(); sshIde != nil {
				requested, ok := numericValue(args["head_limit"])
				limit := globMaxResults()
				if ok && requested > 0 {
					limit = int(requested)
					if limit > globMaxResults() {
						limit = globMaxResults()
					}
				}
				baseDir, _ := args["path"].(string)
				files, err := sshIde.GlobFiles(pattern, baseDir, limit)
				if err != nil {
					return nil, err
				}
				if joined := strings.Join(files, "\n"); joined != "" {
					return joined, nil
				}
				return fmt.Sprintf("No files match the pattern %q.", pattern), nil
			}
		}

		forceSpawned := os.Getenv("TNT_SEARCH_BACKEND") == "rg"
		if forceSpawned && !ripgrepAvailable() {
			// 手写遍历给出的文件集与仓库自己的忽略规则不一致，所以这里直说缺了什么；List 不依赖 ripgrep。
			return nil, errors.New(formatToolError(
				i18n.T("tools.globNeedsRipgrep", nil),
				"Glob is ripgrep's file listing, so the ignore rules it honours are ripgrep's",
				"install ripgrep, or use List for one directory and Search for file contents meanwhile",
			))
		}

		root := workspaceRoot()
		if pathArg, ok := args["path"].(string); ok && pathArg != "" {
			root = resolveToolPath(workspaceRoot(), pathArg)
		}
		if _, err := os.Stat(root); err != nil {
			return nil, errors.New(formatToolError(
				"path does not exist: "+root,
				"there is no directory there to list files under",
				"check the path, or omit it to search the workspace root",
			))
		}
		limit := limitFor()

		// 权限策略自己的路径拒绝也并入列举：拒绝读某文件的规则不能让文件列表交出同一路径。
		deniedGlobs := []string{}
		if services, ok := engine.TryEngineServices(ctx); ok && services.ToolPermissions != nil {
			if perms, isPermissions := services.ToolPermissions.GetState().Permissions.(permissions.ToolPermissions); isPermissions {
				deniedGlobs = permissions.PolicySearchIgnorePatterns(perms)
			}
		}

		files := []string{}
		if forceSpawned {
			argsList := []string{"--files", "--glob", pattern}
			for _, excluded := range DefaultSearchExcludes(root, pattern) {
				argsList = append(argsList, "--glob", "!"+excluded)
			}
			for _, denied := range deniedGlobs {
				argsList = append(argsList, "--glob", "!"+denied)
			}
			argsList = append(argsList, ".")
			command := exec.CommandContext(ctx, "rg", argsList...)
			// 含斜杠的 glob 锚定在工作目录而不是 path 参数，所以在 path 指定的目录下执行，
			// 搜索 "." 让 ripgrep 在各平台都按相对路径段匹配 glob；结果再解析回绝对路径。
			command.Dir = root
			var stdout, stderr strings.Builder
			command.Stdout = &stdout
			command.Stderr = &stderr
			runErr := command.Run()
			if runErr != nil {
				exitCode := -1
				var exitErr *exec.ExitError
				if errors.As(runErr, &exitErr) {
					exitCode = exitErr.ExitCode()
				}
				if exitCode != 1 || strings.TrimSpace(stdout.String()) != "" {
					why := strings.TrimSpace(stderr.String())
					if why == "" {
						why = runErr.Error()
					}
					return nil, errors.New(formatToolError(
						fmt.Sprintf("listing files matching %q failed", pattern),
						why,
						"check the pattern's glob syntax and the path, then retry",
					))
				}
			}
			for _, line := range strings.Split(stdout.String(), "\n") {
				line = strings.TrimSuffix(line, "\r")
				if line == "" {
					continue
				}
				files = append(files, resolveToolPath(root, line))
			}
		} else {
			walked := nativesearch.GlobFiles(nativesearch.NativeGlobOptions{
				Root:          root,
				WorkspaceRoot: workspaceRoot(),
				Pattern:       pattern,
				ExcludeGlobs:  DefaultSearchExcludes(root, pattern),
				DeniedGlobs:   deniedGlobs,
				Signal:        signal,
			})
			files = make([]string, 0, len(walked))
			for _, entry := range walked {
				files = append(files, entry.Path)
			}
		}

		// 最近的在前，路径作平局决胜：相同 mtime（新 checkout 常见）也要每次顺序一致，
		// 不能沿用 ripgrep 的并行遍历顺序。
		sort.SliceStable(files, func(i, j int) bool {
			diff := modifiedAgo(files[j]) - modifiedAgo(files[i])
			if diff != 0 {
				return diff < 0
			}
			return files[i] < files[j]
		})

		// 仅路径数不足以限制回答长度：1000 条长路径会超过会话内联预算而被流层截头；
		// 按字符预算裁剪完整路径，完整列表落盘。
		charBudget := InlineToolResultMaxChars() - 600
		if charBudget < 500 {
			charBudget = 500
		}
		kept := []string{}
		usedChars := 0
		upper := limit
		if upper > len(files) {
			upper = len(files)
		}
		for _, file := range files[:upper] {
			if len(kept) > 0 && usedChars+len([]rune(file))+1 > charBudget {
				break
			}
			kept = append(kept, file)
			usedChars += len([]rune(file)) + 1
		}
		lines := strings.Join(kept, "\n")

		if len(kept) < len(files) {
			rest := len(files) - len(kept)
			spillNote := ""
			if spillPath := SpillToolOutput("Glob", strings.Join(files, "\n")); spillPath != nil {
				spillNote = "; full list saved to " + *spillPath
			}
			noun := "files"
			if rest == 1 {
				noun = "file"
			}
			return fmt.Sprintf("%s\n(%d more %s not listed%s - narrow the pattern or search under a smaller path)", lines, rest, noun, spillNote), nil
		}
		if lines == "" {
			return fmt.Sprintf("No files match the pattern %q.", pattern), nil
		}
		return lines, nil
	},
}

// GlobFilesTool 是 globFilesTool 的导出别名（沿 TS 导出面）。
var GlobFilesTool = globFilesTool
