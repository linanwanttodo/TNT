// Edit 工具：对文件做精确字符串替换；预处理阶段生成 diff 预览，落盘前若文件被外部修改
// 则按原配方重放。
//
// 来源：core/tools/edit.ts
package tools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/retrieval"
	"github.com/linanwanttodo/TNT/internal/core/telemetry"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// EditArgs 是 Edit 工具的参数（EditOperation 加文件路径）。
type EditArgs struct {
	EditOperation
	FilePath string `json:"file_path"`
}

// validateAndResolveFilePath 校验并解析要编辑的文件路径，返回真实路径。
func validateAndResolveFilePath(args map[string]any) (string, error) {
	filePath, _ := args["file_path"].(string)

	if filePath == "" {
		return "", util.NewTntError(
			util.TntErrorReasonFindAndReplaceMissingFilepath,
			formatToolError(
				"file_path is required",
				"the edit names no file to change",
				"pass the path of the file you read, as file_path",
			),
		)
	}

	absolutePath := filePath
	if !filepath.IsAbs(filePath) {
		absolutePath = filepath.Join(workspaceRoot(), filePath)
	}

	clientFs := IsWorkspaceFileServiceActive()
	resolvedPath := absolutePath
	if !clientFs {
		realPath, err := filepath.EvalSymlinks(absolutePath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return "", util.NewTntError(
					util.TntErrorReasonFileNotFound,
					formatToolError(
						fmt.Sprintf("file %s does not exist", filePath),
						"Edit changes an existing file; it cannot create one",
						"check the path with Glob, or create the file with Write or ApplyPatch",
					),
				)
			}
			return "", util.NewTntError(util.TntErrorReasonPathResolutionFailed, err.Error())
		}
		resolvedPath = realPath
	}

	if err := throwIfFileIsSecurityConcern(resolvedPath); err != nil {
		return "", err
	}

	// 客户端持有缓冲区时可以存在磁盘上还没有的文件；那种情况由 preprocess 的读取作权威检查。
	if !clientFs {
		if _, err := os.Stat(resolvedPath); err != nil {
			return "", util.NewTntError(
				util.TntErrorReasonFileNotFound,
				formatToolError(
					fmt.Sprintf("file %s does not exist", filePath),
					"Edit changes an existing file; it cannot create one",
					"check the path with Glob, or create the file with Write or ApplyPatch",
				),
			)
		}
	}

	if !HasSeenFile(resolvedPath) {
		return "", util.NewTntError(
			util.TntErrorReasonEditToolFileNotRead,
			formatToolError(
				fmt.Sprintf("%s has not been read in this session", filePath),
				"an edit is matched against the file's current text, which you have not been shown",
				fmt.Sprintf("use the %s tool to read %s, then retry the edit with text copied from that read", readFileTool.Name, filePath),
			),
		)
	}
	if IsPartialView(resolvedPath) {
		return "", util.NewTntError(
			util.TntErrorReasonEditToolFileNotRead,
			formatToolError(
				fmt.Sprintf("%s has only been injected as a partial view, not read", filePath),
				"the injected excerpt is not the whole file, so matching an edit against it could change text you have not seen",
				fmt.Sprintf("use the %s tool to read %s, then retry the edit with text copied from that read", readFileTool.Name, filePath),
			),
		)
	}

	return resolvedPath, nil
}

// ExactOccurrenceLines 返回精确匹配所在的 1 起始行号，用于失败提示。
func ExactOccurrenceLines(content, needle string) []int {
	if needle == "" {
		return nil
	}
	lines := []int{}
	index := strings.Index(content, needle)
	step := len(needle)
	if step < 1 {
		step = 1
	}
	for index != -1 {
		lines = append(lines, strings.Count(content[:index], "\n")+1)
		next := strings.Index(content[index+step:], needle)
		if next == -1 {
			break
		}
		index += step + next
	}
	return lines
}

// describeEditFailure 把核心查找替换失败转成结构化错误，并补上核心消息缺少的事实：
// 歧义匹配都在哪些行。只有“出现了 3 次”会让模型自己回头找上下文，点名行号让下一次调用
// 一目了然；核心自己的邻近行片段在未命中时保留。
func describeEditFailure(options DescribeEditFailureOptions) (util.TntErrorReason, string) {
	reason := util.TntErrorReasonFileWriteError
	if tntErr, ok := options.Error.(*util.TntError); ok {
		reason = tntErr.Reason
	}
	message := ""
	if options.Error != nil {
		message = options.Error.Error()
	}
	changedNote := ""
	if options.FileChangedSinceRead {
		changedNote = fmt.Sprintf(" %s has changed on disk since it was read, so the text you are matching may no longer be what the file holds.", options.FilePath)
	}

	if reason == util.TntErrorReasonFindAndReplaceMultipleOccurrences {
		lines := ExactOccurrenceLines(options.Content, options.OldString)
		shown := lines
		if len(shown) > 10 {
			shown = shown[:10]
		}
		where := "the matches differ only in whitespace or case, so no exact occurrence can be pointed at"
		if len(lines) > 0 {
			parts := make([]string, 0, len(shown))
			for _, line := range shown {
				parts = append(parts, fmt.Sprint(line))
			}
			plural := "s"
			if len(lines) == 1 {
				plural = ""
			}
			more := ""
			if len(lines) > len(shown) {
				more = fmt.Sprintf(", and %d more", len(lines)-len(shown))
			}
			where = fmt.Sprintf("exact matches start at line%s %s%s", plural, strings.Join(parts, ", "), more)
		}
		return reason, formatToolError(
			"old_string is not unique in "+options.FilePath,
			where+"."+changedNote,
			"include surrounding lines from one of those locations so old_string matches once, or pass replace_all=true to change every occurrence",
		)
	}

	if reason == util.TntErrorReasonFindAndReplaceOldStringNotFound {
		// 核心消息首行重述未命中；后面的最相近行上下文值得原样保留。
		parts := strings.Split(message, "\n")
		context := ""
		if len(parts) > 1 {
			context = strings.Join(parts[1:], "\n")
		}
		if context == "" {
			context = "no line in the file is close to it."
		}
		return reason, formatToolError(
			"old_string was not found in "+options.FilePath,
			context+changedNote,
			fmt.Sprintf("read %s again and copy the exact text, including indentation, then retry", options.FilePath),
		)
	}

	nextStep := fmt.Sprintf("read %s again, then retry with arguments copied from that read", options.FilePath)
	if reason == util.TntErrorReasonFindAndReplaceIdenticalOldAndNewStrings {
		nextStep = "make new_string differ from old_string, or drop the edit if the file already says what you want"
	}
	return reason, formatToolError(message, strings.TrimSpace(changedNote), nextStep)
}

// capDiffForResult 把成功编辑的 diff 控制在内联预算内：否则跨大文件重命名的 diff 会被
// 流层只留头预览，模型看不到自己改动的尾部；完整 diff 落盘，说明里给出路径。
func capDiffForResult(diff, toolName string) string {
	limit := InlineToolResultMaxChars()
	if len([]rune(diff)) <= limit {
		return diff
	}
	note := SpillNote(SpillNoteOptions{
		ToolName:           toolName,
		FullContent:        diff,
		OmittedDescription: fmt.Sprintf("the diff is %s characters, over the %s-character inline limit", formatWithCommas(len([]rune(diff))), formatWithCommas(limit)),
	})
	budget := limit - len([]rune(note)) - 2
	if budget < 0 {
		budget = 0
	}
	kept := util.TruncateOutputFromEnd(diff, budget, "of diff").Output
	return kept + "\n\n" + note
}

// generateDiff 复用 writeFile 的 diff 生成（同包旧代码按 TS 习惯的小写调用）。
func generateDiff(oldContent, newContent, filePath string) string {
	return GenerateDiff(oldContent, newContent, filePath)
}

// editTool 是 Edit 工具。
var editTool = &Tool{
	Name:          "Edit",
	DisplayName:   "Edit",
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Description: fmt.Sprintf(`Performs exact string replacements in a file.

USAGE: 
- ALWAYS use the `+"`%s`"+` tool just before making edits, to understand the file's up-to-date contents and context.
- When editing text from %s tool output, ensure you preserve exact whitespace/indentation.
- Always prefer editing existing files in the codebase. NEVER write new files unless explicitly required.
- Only use emojis if the user explicitly requests it. Avoid adding emojis to files unless asked.
- Use `+"`replace_all`"+` for replacing and renaming strings across the file. This parameter is useful if you want to rename a variable, for instance.

WARNINGS:
- When not using `+"`replace_all`"+`, the edit will FAIL if `+"`old_string`"+` is not unique in the file. Either provide a larger string with more surrounding context to make it unique or use `+"`replace_all`"+` to change every instance of `+"`old_string`"+`.
- The edit will FAIL if you have not recently used the `+"`%s`"+` tool to view up-to-date file contents.`, readFileTool.Name, readFileTool.Name, readFileTool.Name),
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"file_path", "old_string", "new_string"},
		Properties: map[string]ParameterSchema{
			"file_path": {
				Type:        "string",
				Description: "Absolute or relative path to the file to modify. Absolute preferred",
			},
			"old_string": {
				Type:        "string",
				Description: "The text to replace - must be exact including whitespace/indentation",
			},
			"new_string": {
				Type:        "string",
				Description: "The text to replace it with (MUST be different from old_string)",
			},
			"replace_all": {
				Type:        "boolean",
				Description: "Replace all occurrences of old_string (default false)",
			},
		},
	},
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		restored, err := util.RestoreRedactedSecretsForWrite(args)
		if err != nil {
			return PreprocessToolCallResult{}, err
		}
		argsMap, _ := restored.(map[string]any)
		if argsMap == nil {
			argsMap = args
		}
		oldStringValue := argsMap["old_string"]
		newStringValue := argsMap["new_string"]
		replaceAllValue := argsMap["replace_all"]

		resolvedPath, err := validateAndResolveFilePath(argsMap)
		if err != nil {
			return PreprocessToolCallResult{}, err
		}

		ctx := context.Background()
		read, err := ReadWorkspaceTextFile(ctx, resolvedPath)
		if err != nil {
			return PreprocessToolCallResult{}, err
		}
		oldContent := read.Content

		validated, err := validateSingleEdit(oldStringValue, newStringValue, replaceAllValue, nil)
		var newContent string
		if err == nil {
			newContent, err = executeFindAndReplace(oldContent, validated.OldString, validated.NewString, validated.ReplaceAll, 0)
		}
		if err != nil {
			oldString := ""
			if text, ok := oldStringValue.(string); ok {
				oldString = text
			}
			reason, message := describeEditFailure(DescribeEditFailureOptions{
				Error:                err,
				FilePath:             resolvedPath,
				Content:              oldContent,
				OldString:            oldString,
				FileChangedSinceRead: ChangedSinceSeen(resolvedPath),
			})
			InvalidateReadView(resolvedPath)
			return PreprocessToolCallResult{}, util.NewTntError(reason, message)
		}

		// 生成预览 diff。
		diff := GenerateDiff(oldContent, newContent, resolvedPath)
		return PreprocessToolCallResult{
			Args: map[string]any{
				"resolvedPath": resolvedPath,
				"newContent":   newContent,
				"oldContent":   oldContent,
				"oldString":    validated.OldString,
				"newString":    validated.NewString,
				"replaceAll":   validated.ReplaceAll,
			},
			Preview: []ToolCallPreview{
				{Type: "text", Content: "Will make the following changes:"},
				{Type: "diff", Content: diff},
			},
		}, nil
	},
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		restored, restoreErr := util.RestoreRedactedSecretsForWrite(args)
		if restoreErr == nil {
			if argsMap, ok := restored.(map[string]any); ok {
				args = argsMap
			}
		}
		resolvedPath, _ := args["resolvedPath"].(string)
		newContent, _ := args["newContent"].(string)
		oldContent, _ := args["oldContent"].(string)

		ctx := context.Background()
		if runCtx != nil && runCtx.Signal != nil {
			ctx = runCtx.Signal
		}
		failure := func(cause error) error {
			return util.NewTntError(
				util.TntErrorReasonFileWriteError,
				formatToolError(
					fmt.Sprintf("failed to edit %s", resolvedPath),
					errorMessage(cause),
					"read the file to see its current state before retrying; the edit may not have been written",
				),
			)
		}

		current, err := ReadWorkspaceTextFile(ctx, resolvedPath)
		if err != nil {
			return nil, failure(err)
		}
		rebased := current.Content != oldContent

		plan := RebasePlan{
			CurrentContent: current.Content,
			BaseContent:    oldContent,
			PlannedContent: newContent,
		}
		if oldString, hasOld := args["oldString"].(string); hasOld {
			if newString, hasNew := args["newString"].(string); hasNew {
				replaceAll, _ := args["replaceAll"].(bool)
				plan.Recipe = &SingleEditRecipe{OldString: oldString, NewString: newString, ReplaceAll: replaceAll}
			}
		}

		nextContent, err := rebaseSingleEdit(plan)
		if err != nil {
			if tntErr, ok := err.(*util.TntError); ok {
				return nil, tntErr
			}
			return nil, failure(err)
		}
		snapshotBeforeWrite(resolvedPath)
		written, err := WriteWorkspaceTextFile(ctx, resolvedPath, nextContent, nil)
		if err != nil {
			return nil, failure(err)
		}
		MarkFileAsSeen(written.RealPath)
		retrieval.ScheduleFileRefresh(ctx, written.RealPath)

		added, removed := telemetry.CalculateLinesOfCodeDiff(current.Content, nextContent)
		language := telemetry.GetLanguageFromFilePath(resolvedPath)
		if added > 0 {
			telemetry.TelemetryServiceInstance.RecordLinesOfCodeModified("added", float64(added), language)
		}
		if removed > 0 {
			telemetry.TelemetryServiceInstance.RecordLinesOfCodeModified("removed", float64(removed), language)
		}

		// 生成结果展示用 diff。
		diff := GenerateDiff(current.Content, nextContent, resolvedPath)
		lines := []string{fmt.Sprintf("%s %s", MARKER_FILE_EDITED, resolvedPath)}
		if rebased {
			lines = append(lines, i18n.T("tools.editReapplied", nil))
		}
		lines = append(lines, "Diff:\n"+capDiffForResult(diff, "Edit"))
		return strings.Join(lines, "\n"), nil
	},
}

// EditTool 是 editTool 的导出别名（沿 TS 导出面）。
var EditTool = editTool
