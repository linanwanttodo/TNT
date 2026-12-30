// References 工具：通过语言服务器查找某位置的符号引用（文本搜索无法区分作用域与别名）。
// 来源：core/tools/references.ts
package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const maxReferences = 50

type referencesAtProvider interface {
	ReferencesAt(file string, line, character int, includeDeclaration bool) ([]lspLocation, error)
}

// referencesTool 是 References 工具。
var referencesTool = Tool{
	Name:        "References",
	DisplayName: "References",
	Description: `Ask the project's language servers for every reference to the symbol at a position.
Use this to find call sites, imports and other uses after FindSymbol gives you the declaration. Positions are counted from 1, as they appear in an editor.
Returns nothing when the project has no language server configured.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"file_path", "line", "character"},
		Properties: map[string]ParameterSchema{
			"file_path": {
				Type:        "string",
				Description: "Path to the file, absolute or relative to the project",
			},
			"line":      {Type: "number", Description: "Line number, counting from 1"},
			"character": {Type: "number", Description: "Column number, counting from 1"},
			"include_declaration": {
				Type:        "boolean",
				Description: "Whether the declaration itself is included; default true",
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		filePath, _ := args["file_path"].(string)
		if strings.TrimSpace(filePath) == "" {
			return formatToolError(
				"References needs a file_path argument.",
				"references are looked up from one position",
				"pass file_path as a string relative to the workspace root",
			), nil
		}
		line, lineOK := asInt(args["line"])
		character, characterOK := asInt(args["character"])
		if !lineOK || !characterOK || line < 1 || character < 1 {
			return formatToolError(
				"References needs a line and a character, both counting from 1.",
				"references are looked up at one position",
				"pass line and character as whole numbers starting at 1",
			), nil
		}
		root := workspaceRoot()
		absolute := filePath
		if !filepath.IsAbs(absolute) {
			absolute = filepath.Join(root, filePath)
		}
		if _, err := os.Stat(absolute); err != nil {
			return formatToolError(
				"No such file: "+filePath,
				"there is no file at that path to search references",
				"check the path with Glob or List and pass the path it returns",
			), nil
		}

		manager := getLspManager()
		if manager == nil {
			return noLanguageServerGuidance, nil
		}
		running, err := manager.EnsureStarted(root, absolute)
		if err != nil {
			return formatToolError(
				"The language server could not be started.",
				err.Error(),
				"check the lspServers configuration and retry",
			), nil
		}
		if running == 0 {
			return noLanguageServerGuidance, nil
		}
		provider, ok := manager.(referencesAtProvider)
		if !ok {
			return noLanguageServerGuidance, nil
		}
		includeDeclaration := true
		if raw, ok := args["include_declaration"].(bool); ok && !raw {
			includeDeclaration = false
		}
		locations, err := provider.ReferencesAt(absolute, line, character, includeDeclaration)
		if err != nil {
			return formatToolError(
				"The language server did not answer the request.",
				err.Error(),
				"retry once, or use Search instead",
			), nil
		}
		if len(locations) == 0 {
			return fmt.Sprintf("No references found at %s:%d:%d. The language server may not index this project yet, or the symbol has no uses.", filePath, line, character), nil
		}
		shown := locations
		if len(shown) > maxReferences {
			shown = shown[:maxReferences]
		}
		lines := make([]string, 0, len(shown))
		for _, location := range shown {
			if location.Range == nil || location.Range.Start == nil {
				lines = append(lines, describeLspURI(location.URI))
				continue
			}
			start := location.Range.Start
			lines = append(lines, fmt.Sprintf("%s:%d:%d", describeLspURI(location.URI), start.Line+1, start.Character+1))
		}
		cut := ""
		if len(locations) > len(shown) {
			cut = fmt.Sprintf("\n[showing %d of %d; move the position closer to the declaration for the rest]", len(shown), len(locations))
		}
		return fmt.Sprintf("%d reference(s) to the symbol at %s:%d:%d:\n%s%s", len(locations), filePath, line, character, strings.Join(lines, "\n"), cut), nil
	},
}
