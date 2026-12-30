// 多编辑工具定义：一次工具调用内对同一文件按顺序执行多个查找替换。
// 来源：core/tools/definitions/multiEdit.ts
package definitions

import (
	"context"
	"errors"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

// EditOperation 是单条编辑操作。
type EditOperation struct {
	OldString  string `json:"old_string"`
	NewString  string `json:"new_string"`
	ReplaceAll *bool  `json:"replace_all,omitempty"`
}

// MultiEditArgs 是多编辑工具参数。
type MultiEditArgs struct {
	Filepath string          `json:"filepath"`
	Edits    []EditOperation `json:"edits"`
}

// shortcut: core/edit/searchAndReplace（batch 12）尚未落盘，先以钩子占位；落盘后改为直接调用其多编辑校验与执行。
type multiEditValidation struct {
	Edits []EditOperation
}

var validateMultiEditFn = func(args map[string]any) (multiEditValidation, error) {
	return multiEditValidation{}, errors.New("multi-edit validation is unavailable until core/edit/searchAndReplace is ported")
}

var validateMultiEditFilepathFn = func(filepath any, ide core.IDE) (string, error) {
	return "", errors.New("search-and-replace filepath validation is unavailable until core/edit/searchAndReplace is ported")
}

var executeMultiFindAndReplaceFn = func(fileContent string, edits []EditOperation) (string, error) {
	return "", errors.New("multi-edit execution is unavailable until core/edit/searchAndReplace is ported")
}

// MultiEditTool 对应 TS 的 multiEditTool。
var MultiEditTool = core.Tool{
	Type:         "function",
	DisplayTitle: "Multi Edit",
	WouldLikeTo:  "edit {{{ filepath }}}",
	IsCurrently:  "editing {{{ filepath }}}",
	HasAlready:   "edited {{{ filepath }}}",
	Group:        BuiltInGroupName,
	Readonly:     false,
	IsInstant:    false,
	Function: core.ToolFunction{
		Name: BuiltInToolNames.MultiEdit,
		Description: fmt.Sprintf(`Use this tool to make multiple edits to a single file in one operation. It allows you to perform multiple find-and-replace operations efficiently. 

To make multiple edits to a file, provide the following:
1. filepath: The path to the file to modify, RELATIVE to the project/workspace root (verify the directory path is correct)
2. edits: An array of edit operations to perform, where each edit contains:
   - old_string: The text to replace (must match the old file contents exactly, including all whitespace/indentation)
   - new_string: The edited text to replace the old_string
   - replace_all: Replace all occurrences of old_string. This parameter is optional and defaults to false.

IMPORTANT:
- Files may be modified between tool calls by users, linters, etc, so always make all edits in one tool call where possible. For example, do not only edit imports if there are other changes in the file, as unused imports may be removed by a linter between tool calls.
- All edits are applied in sequence, in the order they are provided
- Each edit operates on the result of the previous edit, so plan your edits carefully to avoid conflicts between sequential operations
- Edits are atomic - all edits must be valid for the operation to succeed - if any edit fails, none will be applied
- This tool is ideal when you need to make several changes to different parts of the same file

CRITICAL REQUIREMENTS:
1. ALWAYS use the %s tool just before making edits, to understand the file's up-to-date contents and context. The user can also edit the file while you are working with it.
2. %s
3. When making edits:
- Ensure all edits result in idiomatic, correct code
- Do not leave the code in a broken state
- Only use emojis if the user explicitly requests it. Avoid adding emojis to files unless asked
- Use replace_all for replacing and renaming all matches for a string across the file. This parameter is useful if you want to rename a variable, for instance

WARNINGS:
- If earlier edits affect the text that later edits are trying to find, files can become mangled
- The tool will fail if edits.old_string doesn't match the file contents exactly (including whitespace)
- The tool will fail if edits.old_string and edits.new_string are the same - they MUST be different`, BuiltInToolNames.ReadFile, NoParallelToolCallingInstruction),
		Parameters: map[string]any{
			"type":     "object",
			"required": []any{"filepath", "edits"},
			"properties": map[string]any{
				"filepath": map[string]any{
					"type":        "string",
					"description": "The path to the file to modify, relative to the root of the workspace",
				},
				"edits": map[string]any{
					"type":        "array",
					"description": "Array of edit operations to perform sequentially on the file",
					"items": map[string]any{
						"type":     "object",
						"required": []any{"old_string", "new_string"},
						"properties": map[string]any{
							"old_string": map[string]any{
								"type":        "string",
								"description": "The text to replace (exact match including whitespace/indentation)",
							},
							"new_string": map[string]any{
								"type":        "string",
								"description": "The text to replace it with. MUST be different than old_string.",
							},
							"replace_all": map[string]any{
								"type":        "boolean",
								"description": "Replace all occurrences of old_string (default false) in the file",
							},
						},
					},
				},
			},
		},
	},
	SystemMessageDescription: &core.ToolSystemMessageDescription{
		Prefix: fmt.Sprintf(`To make multiple edits to a single file, use the %s tool with a filepath (relative to the root of the workspace) and an array of edit operations.

  For example, you could respond with:`, BuiltInToolNames.MultiEdit),
		ExampleArgs: []any{
			[]any{"filepath", "path/to/file.ts"},
			[]any{"edits", "[\n  { \"old_string\": \"const oldVar = 'value'\", \"new_string\": \"const newVar = 'updated'\" },\n  { \"old_string\": \"oldFunction()\", \"new_string\": \"newFunction()\", \"replace_all\": true }\n]"},
		},
	},
	DefaultToolPolicy: terminal_security.ToolPolicyAllowedWithPermission,
	PreprocessArgs: func(ctx context.Context, args map[string]any, ide core.IDE) (map[string]any, error) {
		restored, err := util.RestoreRedactedSecretsForWrite(args)
		if err != nil {
			return nil, err
		}
		restoredArgs, _ := restored.(map[string]any)
		validation, err := validateMultiEditFn(restoredArgs)
		if err != nil {
			return nil, err
		}
		fileURI, err := validateMultiEditFilepathFn(restoredArgs["filepath"], ide)
		if err != nil {
			return nil, err
		}
		editingFileContents, err := ide.ReadFile(ctx, fileURI)
		if err != nil {
			return nil, err
		}
		newFileContents, err := executeMultiFindAndReplaceFn(editingFileContents, validation.Edits)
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
