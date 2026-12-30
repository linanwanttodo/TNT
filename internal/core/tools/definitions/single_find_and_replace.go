// 单次查找替换工具定义；预处理校验参数、读取文件并预演替换结果。
// 来源：core/tools/definitions/singleFindAndReplace.ts
package definitions

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/edit/searchandreplace"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

// SingleFindAndReplaceArgs 是单次查找替换工具参数。
type SingleFindAndReplaceArgs struct {
	Filepath   string `json:"filepath"`
	OldString  string `json:"old_string"`
	NewString  string `json:"new_string"`
	ReplaceAll *bool  `json:"replace_all,omitempty"`
}

type singleEditValidation struct {
	OldString  string
	NewString  string
	ReplaceAll bool
}

var validateSingleEditFn = func(oldString, newString, replaceAll any) (singleEditValidation, error) {
	if replaceAll == nil {
		replaceAll = searchandreplace.Undefined
	}
	validated, err := searchandreplace.ValidateSingleEdit(oldString, newString, replaceAll, nil)
	if err != nil {
		return singleEditValidation{}, err
	}
	replaceAllValue := validated.ReplaceAll != nil && *validated.ReplaceAll
	return singleEditValidation{OldString: validated.OldString, NewString: validated.NewString, ReplaceAll: replaceAllValue}, nil
}

var validateSingleFilePathFn = func(filepath any, ide core.IDE) (string, error) {
	return searchandreplace.ValidateSearchAndReplaceFilepath(context.Background(), filepath, ide)
}

var executeFindAndReplaceFn = searchandreplace.ExecuteFindAndReplace

// SingleFindAndReplaceTool 对应 TS 的 singleFindAndReplaceTool。
var SingleFindAndReplaceTool = core.Tool{
	Type:         "function",
	DisplayTitle: "Find and Replace",
	WouldLikeTo:  "edit {{{ filepath }}}",
	IsCurrently:  "editing {{{ filepath }}}",
	HasAlready:   "edited {{{ filepath }}}",
	Group:        BuiltInGroupName,
	Readonly:     false,
	IsInstant:    false,
	Function: core.ToolFunction{
		Name:        BuiltInToolNames.SingleFindAndReplace,
		Description: "Performs exact string replacements in a file.\n\nIMPORTANT:\n- ALWAYS use the `" + BuiltInToolNames.ReadFile + "` tool just before making edits, to understand the file's up-to-date contents and context. The user can also edit the file while you are working with it.\n- " + NoParallelToolCallingInstruction + "\n- When editing text from `" + BuiltInToolNames.ReadFile + "` tool output, ensure you preserve exact whitespace/indentation.\n- Only use emojis if the user explicitly requests it. Avoid adding emojis to files unless asked.\n- Use `replace_all` for replacing and renaming strings across the file. This parameter is useful if you want to rename a variable, for instance.\n\nWARNINGS:\n- When not using `replace_all`, the edit will FAIL if `old_string` is not unique in the file. Either provide a larger string with more surrounding context to make it unique or use `replace_all` to change every instance of `old_string`.\n- The edit will likely fail if you have not recently used the `" + BuiltInToolNames.ReadFile + "` tool to view up-to-date file contents.",
		Parameters: map[string]any{
			"type":     "object",
			"required": []any{"filepath", "old_string", "new_string"},
			"properties": map[string]any{
				"filepath": map[string]any{
					"type":        "string",
					"description": "The path to the file to modify, relative to the root of the workspace",
				},
				"old_string": map[string]any{
					"type":        "string",
					"description": "The text to replace - must be exact including whitespace/indentation",
				},
				"new_string": map[string]any{
					"type":        "string",
					"description": "The text to replace it with (MUST be different from old_string)",
				},
				"replace_all": map[string]any{
					"type":        "boolean",
					"description": "Replace all occurrences of old_string (default false)",
				},
			},
		},
	},
	SystemMessageDescription: &core.ToolSystemMessageDescription{
		Prefix: fmt.Sprintf(`To perform exact string replacements in files, use the %s tool with a filepath (relative to the root of the workspace) and the strings to find and replace.

  For example, you could respond with:`, BuiltInToolNames.SingleFindAndReplace),
		ExampleArgs: []any{
			[]any{"filepath", "path/to/file.ts"},
			[]any{"old_string", "const oldVariable = 'value'"},
			[]any{"new_string", "const newVariable = 'updated'"},
			[]any{"replace_all", "false"},
		},
	},
	DefaultToolPolicy: terminal_security.ToolPolicyAllowedWithPermission,
	PreprocessArgs: func(ctx context.Context, args map[string]any, ide core.IDE) (map[string]any, error) {
		restored, err := util.RestoreRedactedSecretsForWrite(args)
		if err != nil {
			return nil, err
		}
		restoredArgs, _ := restored.(map[string]any)
		validation, err := validateSingleEditFn(restoredArgs["old_string"], restoredArgs["new_string"], restoredArgs["replace_all"])
		if err != nil {
			return nil, err
		}
		fileURI, err := validateSingleFilePathFn(restoredArgs["filepath"], ide)
		if err != nil {
			return nil, err
		}
		editingFileContents, err := ide.ReadFile(ctx, fileURI)
		if err != nil {
			return nil, err
		}
		newFileContents, err := executeFindAndReplaceFn(editingFileContents, validation.OldString, validation.NewString, validation.ReplaceAll, 0)
		if err != nil {
			return nil, err
		}
		out := make(map[string]any, len(restoredArgs)+3)
		for k, v := range restoredArgs {
			out[k] = v
		}
		out["fileUri"] = fileURI
		out["editingFileContents"] = editingFileContents
		out["newFileContents"] = newFileContents
		return out, nil
	},
}
