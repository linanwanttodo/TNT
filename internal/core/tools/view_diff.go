// 文件用途：Diff 工具：查看 git 仓库中所有未提交改动，校验路径存在且位于 git 工作树内。
//
// 来源：core/tools/viewDiff.ts
package tools

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const defaultDiffMaxChars = 50000

func getDiffMaxChars(contextWindow *int) int {
	return util.EnvOrScaledOutputChars(os.Getenv("TNT_DIFF_MAX_OUTPUT_LENGTH"), defaultDiffMaxChars, contextWindow)
}

func runGit(ctx context.Context, repoPath string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = repoPath
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

// viewDiffTool 是 Diff 工具定义。
var viewDiffTool = &Tool{
	Name:        "Diff",
	DisplayName: "Diff",
	Description: "View all uncommitted changes in the git repository",
	Parameters: ToolParametersSchema{
		Type: "object",
		Properties: map[string]ParameterSchema{
			"path": {
				Type:        "string",
				Description: "The path to the git repository (defaults to current directory)",
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		return PreprocessToolCallResult{
			Args: args,
			Preview: []ToolCallPreview{
				{Type: "text", Content: "Will show git diff"},
			},
		}, nil
	},
	Run: func(args map[string]any, runContext *ToolRunContext) (ToolRunResult, error) {
		ctx := context.Background()
		var contextWindow *int
		if runContext != nil {
			contextWindow = runContext.ContextWindow
			if runContext.Signal != nil {
				ctx = runContext.Signal
			}
		}
		repoPath, _ := args["path"].(string)
		if repoPath == "" {
			repoPath = util.WorkspaceRoot(ctx)
		}
		if _, err := os.Stat(repoPath); err != nil {
			return FormatToolError(FormatToolErrorOptions{
				What:     fmt.Sprintf("Path does not exist: %s", repoPath),
				Why:      "there is no directory at that path to diff",
				NextStep: "check the path with Glob or List, or omit path to diff the workspace root",
			}), nil
		}

		if _, _, err := runGit(ctx, repoPath, "rev-parse", "--is-inside-work-tree"); err != nil {
			return FormatToolError(FormatToolErrorOptions{
				What:     fmt.Sprintf("The specified path is not a git repository: %s", repoPath),
				Why:      "ViewDiff reads changes from git, and this directory is outside a git work tree",
				NextStep: "pass a path inside the project's git repository, or omit path when the workspace itself is a repository",
			}), nil
		}

		stdout, stderr, err := runGit(ctx, repoPath, "diff")
		if err != nil {
			return FormatToolError(FormatToolErrorOptions{
				What:     "running git diff failed",
				Why:      err.Error(),
				NextStep: "check that the path is inside a git repository and that git is available, then retry",
			}), nil
		}
		if stderr != "" {
			return FormatToolError(FormatToolErrorOptions{
				What:     "git diff failed",
				Why:      strings.TrimSpace(stderr),
				NextStep: "check that the repository has a valid working tree, then retry ViewDiff",
			}), nil
		}
		if strings.TrimSpace(stdout) == "" {
			return "No changes detected in the git repository.", nil
		}
		maxChars := getDiffMaxChars(contextWindow)
		truncated := util.TruncateOutputFromEnd(stdout, maxChars, "diff output")
		return fmt.Sprintf("Git diff for repository at %s:\n\n%s", repoPath, truncated.Output), nil
	},
}

// ViewDiffTool 导出 Diff 工具（对应 TS 的 viewDiffTool）。
var ViewDiffTool = viewDiffTool
