// MultiEdit 工具：一次调用对单个文件按顺序执行多处查找替换；全部成功才落盘。
// 来源：core/tools/multiEdit.ts
package tools

import (
	"context"
	"fmt"
	"regexp"
	"strconv"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/retrieval"
	"github.com/linanwanttodo/TNT/internal/core/telemetry"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// EditOperation 是一次查找替换操作。
type EditOperation struct {
	OldString  string `json:"old_string"`
	NewString  string `json:"new_string"`
	ReplaceAll *bool  `json:"replace_all,omitempty"`
}

// MultiEditArgs 是 MultiEdit 的参数。
type MultiEditArgs struct {
	FilePath string          `json:"file_path"`
	Edits    []EditOperation `json:"edits"`
}

var multiEditIndexRe = regexp.MustCompile(`(?i)index (\d+)`)
var errorPrefixRe = regexp.MustCompile(`^Error: `)

// multiEditTool 是 MultiEdit 工具。
var multiEditTool = Tool{
	Name:          "MultiEdit",
	DisplayName:   "MultiEdit",
	Description:   multiEditDescription(),
	Parameters:    multiEditParameters(),
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		restored, err := util.RestoreRedactedSecretsForWrite(args)
		if err != nil {
			return PreprocessToolCallResult{}, err
		}
		argsMap, _ := restored.(map[string]any)
		resolvedPath, err := validateAndResolveFilePath(argsMap)
		if err != nil {
			return PreprocessToolCallResult{}, err
		}
		ctx := context.Background()
		read, err := ReadWorkspaceTextFile(ctx, resolvedPath)
		if err != nil {
			return PreprocessToolCallResult{}, err
		}
		currentContent := read.Content
		edits := multiEditEditsFromAny(argsMap["edits"])
		var newContent string
		validated, err := validateMultiEdit(edits)
		if err == nil {
			edits = validated
			newContent, err = executeMultiFindAndReplace(currentContent, edits)
		}
		if err != nil {
			// 核心报错会带失败编辑的下标；定位该编辑的 old_string 以给出上下文。
			message := ""
			if err != nil {
				message = err.Error()
			}
			indexMatch := multiEditIndexRe.FindStringSubmatch(message)
			var failing *EditOperation
			if indexMatch != nil {
				if index, convErr := strconv.Atoi(indexMatch[1]); convErr == nil && index >= 0 && index < len(edits) {
					failing = &edits[index]
				}
			}
			if failing == nil {
				if rawEdits, ok := argsMap["edits"].([]any); ok && len(rawEdits) > 0 {
					if firstEdit, ok := rawEdits[0].(map[string]any); ok {
						oldStr, _ := firstEdit["old_string"].(string)
						failing = &EditOperation{OldString: oldStr}
					}
				}
			}
			oldString := ""
			if failing != nil {
				oldString = failing.OldString
			}
			reason, describedMessage := describeEditFailure(DescribeEditFailureOptions{
				Error:                err,
				FilePath:             resolvedPath,
				Content:              currentContent,
				OldString:            oldString,
				FileChangedSinceRead: changedSinceSeen(resolvedPath),
			})
			if indexMatch != nil {
				describedMessage = errorPrefixRe.ReplaceAllString(describedMessage, "Error: edit at index "+indexMatch[1]+" failed - ")
			}
			return PreprocessToolCallResult{}, util.NewTntError(reason, describedMessage)
		}

		diff := generateDiff(currentContent, newContent, resolvedPath)
		noun := "edits"
		if len(edits) == 1 {
			noun = "edit"
		}
		nextArgs := map[string]any{
			"file_path":       resolvedPath,
			"newContent":      newContent,
			"originalContent": currentContent,
			"editCount":       len(edits),
			"edits":           edits,
		}
		return PreprocessToolCallResult{
			Args: nextArgs,
			Preview: []ToolCallPreview{
				{Type: "text", Content: fmt.Sprintf("Will apply %d %s to %s:", len(edits), noun, resolvedPath)},
				{Type: "diff", Content: diff},
			},
		}, nil
	},
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		ctx := context.Background()
		if runCtx != nil && runCtx.Signal != nil {
			ctx = runCtx.Signal
		}
		filePath, _ := args["file_path"].(string)
		newContent, _ := args["newContent"].(string)
		originalContent, _ := args["originalContent"].(string)
		editCount := 0
		if count, ok := args["editCount"].(int); ok {
			editCount = count
		} else if count, ok := args["editCount"].(float64); ok {
			editCount = int(count)
		}
		edits := multiEditEditsFromAny(args["edits"])

		restored, err := util.RestoreRedactedSecretsForWrite(map[string]any{
			"file_path":       filePath,
			"newContent":      newContent,
			"originalContent": originalContent,
			"editCount":       editCount,
			"edits":           edits,
		})
		if err == nil {
			if restoredMap, ok := restored.(map[string]any); ok {
				filePath, _ = restoredMap["file_path"].(string)
				newContent, _ = restoredMap["newContent"].(string)
				originalContent, _ = restoredMap["originalContent"].(string)
			}
		}

		current, err := ReadWorkspaceTextFile(ctx, filePath)
		if err != nil {
			return nil, util.NewTntError(util.TntErrorReasonFileWriteError, formatToolError(
				fmt.Sprintf("failed to edit %s", filePath),
				err.Error(),
				"read the file to see its current state before retrying; the edits are atomic, so none of them was written",
			))
		}
		rebased := current.Content != originalContent
		nextContent, err := rebaseMultiEdit(RebasePlan{
			CurrentContent: current.Content,
			BaseContent:    originalContent,
			PlannedContent: newContent,
			Edits:          edits,
		})
		if err != nil {
			if tntErr, ok := err.(*util.TntError); ok {
				return nil, tntErr
			}
			return nil, util.NewTntError(util.TntErrorReasonFileWriteError, formatToolError(
				fmt.Sprintf("failed to edit %s", filePath),
				err.Error(),
				"read the file to see its current state before retrying; the edits are atomic, so none of them was written",
			))
		}
		snapshotBeforeWrite(filePath)
		written, err := WriteWorkspaceTextFile(ctx, filePath, nextContent, nil)
		if err != nil {
			return nil, util.NewTntError(util.TntErrorReasonFileWriteError, formatToolError(
				fmt.Sprintf("failed to edit %s", filePath),
				err.Error(),
				"read the file to see its current state before retrying; the edits are atomic, so none of them was written",
			))
		}
		markFileAsSeen(written.RealPath)
		retrieval.ScheduleFileRefresh(ctx, written.RealPath)

		added, removed := telemetry.CalculateLinesOfCodeDiff(current.Content, nextContent)
		language := telemetry.GetLanguageFromFilePath(filePath)
		if added > 0 {
			recordLinesOfCodeModified("added", added, language)
		}
		if removed > 0 {
			recordLinesOfCodeModified("removed", removed, language)
		}

		diff := generateDiff(current.Content, nextContent, filePath)
		noun := "edits"
		if editCount == 1 {
			noun = "edit"
		}
		lines := []string{fmt.Sprintf("%s %s with %d %s", MARKER_FILE_EDITED, filePath, editCount, noun)}
		if rebased {
			lines = append(lines, i18n.T("tools.editReapplied", nil))
		}
		lines = append(lines, "Diff:\n"+capDiffForResult(diff, "MultiEdit"))
		return joinLines(lines), nil
	},
}

func joinLines(lines []string) string {
	out := ""
	for i, line := range lines {
		if i > 0 {
			out += "\n"
		}
		out += line
	}
	return out
}

func multiEditEditsFromAny(raw any) []EditOperation {
	out := []EditOperation{}
	switch list := raw.(type) {
	case []EditOperation:
		return list
	case []any:
		for _, item := range list {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			op := EditOperation{}
			if v, ok := m["old_string"].(string); ok {
				op.OldString = v
			}
			if v, ok := m["new_string"].(string); ok {
				op.NewString = v
			}
			if v, ok := m["replace_all"].(bool); ok {
				op.ReplaceAll = &v
			}
			out = append(out, op)
		}
	}
	return out
}

func multiEditDescription() string {
	return fmt.Sprintf(`Use this tool to make multiple edits to a single file in one operation. It allows you to perform multiple find-and-replace operations efficiently. 
Prefer this tool over the %s tool when you need to make multiple edits to the same file.

To make multiple edits to a file, provide the following:
1. file_path: The absolute path to the file to modify. Relative paths can also be used (resolved against cwd) but absolute is preferred
2. edits: An array of edit operations to perform, where each edit contains:
   - old_string: The text to replace (must match the file contents exactly, including all whitespace/indentation)
   - new_string: The edited text to replace the old_string
   - replace_all: Replace all occurrences of old_string. This parameter is optional and defaults to false.

IMPORTANT:
- Files may be modified between tool calls by users, linters, etc, so always make all edits in one tool call where possible. For example, do not only edit imports if there are other changes in the file, as unused imports may be removed by a linter between tool calls.
- All edits are applied in sequence, in the order they are provided
- Each edit operates on the result of the previous edit, so plan your edits carefully to avoid conflicts between sequential operations
- Edits are atomic - all edits must be valid for the operation to succeed - if any edit fails, none will be applied
- This tool is ideal when you need to make several changes to different parts of the same file

CRITICAL REQUIREMENTS:
1. ALWAYS use the %s tool just before making edits, to understand the file's up-to-date contents and context
2. When making edits:
- Ensure all edits result in idiomatic, correct code
- Do not leave the code in a broken state
- Always use absolute file paths (starting with /)
- Only use emojis if the user explicitly requests it. Avoid adding emojis to files unless asked.
- Use replace_all for replacing and renaming strings across the file. This parameter is useful if you want to rename a variable for instance.
- Empty old_string can be used to insert content at the beginning of a file

WARNINGS:
- If earlier edits affect the text that later edits are trying to find, files can become mangled
- The tool will fail if edits.old_string doesn't match the file contents exactly (including whitespace)
- The tool will fail if edits.old_string and edits.new_string are the same - they MUST be different
- The tool will fail if you have not used the %s tool to read the file in this session
- The tool will fail if the file does not exist - it cannot create new files
- This tool cannot create new files - the file must already exist`, editTool.Name, readFileTool.Name, readFileTool.Name)
}

func multiEditParameters() ToolParametersSchema {
	return ToolParametersSchema{
		Type:     "object",
		Required: []string{"file_path", "edits"},
		Properties: map[string]ParameterSchema{
			"file_path": {
				Type:        "string",
				Description: "Absolute or relative path to the file to modify. Absolute preferred",
			},
			"edits": {
				Type:        "array",
				Description: "Array of edit operations to perform sequentially on the file",
				Items: &ParameterSchemaItems{
					Type:     "object",
					Required: []string{"old_string", "new_string"},
					Properties: map[string]ParameterSchema{
						"old_string": {
							Type:        "string",
							Description: "The text to replace (exact match including whitespace/indentation)",
						},
						"new_string": {
							Type:        "string",
							Description: "The text to replace it with. MUST be different than old_string.",
						},
						"replace_all": {
							Type:        "boolean",
							Description: "Replace all occurrences of old_string (default false) in the file",
						},
					},
				},
			},
		},
	}
}

// RebasePlan 是 rebase 编辑的输入（与 editRebase.ts 的 RebasePlan 对齐）。
type RebasePlan struct {
	CurrentContent string
	BaseContent    string
	PlannedContent string
	Recipe         *SingleEditRecipe
	Edits          []EditOperation
}

// SingleEditRecipe 是单次编辑配方。
type SingleEditRecipe struct {
	OldString  string
	NewString  string
	ReplaceAll bool
}

// recordLinesOfCodeModified 是遥测 hook：telemetryService（batch 09）落盘后注入。
// shortcut: telemetryService 尚未落盘，默认不记录。
var recordLinesOfCodeModifiedHook func(kind string, count int, language string)

func recordLinesOfCodeModified(kind string, count int, language string) {
	if recordLinesOfCodeModifiedHook != nil {
		recordLinesOfCodeModifiedHook(kind, count, language)
	}
}

// DescribeEditFailureOptions 是 describeEditFailure 的入参。
type DescribeEditFailureOptions struct {
	Error                error
	FilePath             string
	Content              string
	OldString            string
	FileChangedSinceRead bool
}
