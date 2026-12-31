// 文件用途：RenameSymbol 工具：向语言服务器询问符号重命名需要的编辑，
// 先给出跨文件预览，确认 apply 后一次性落盘，避免文本替换漏改或误改同名符号。
package tools

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/linanwanttodo/TNT/internal/core/lsp"
	"github.com/linanwanttodo/TNT/internal/core/retrieval"
)

const maxRenamePreviewEdits = 50

type lspRenamePort interface {
	RenameAt(file string, line, character int, newName string) (*lsp.LspWorkspaceEdit, error)
}

// renameSymbolTool 是 RenameSymbol 工具。
var renameSymbolTool = Tool{
	Name:        "RenameSymbol",
	DisplayName: "Rename Symbol",
	Description: `Rename the symbol at a position across the project through the language server.
Positions are counted from 1, as they appear in an editor. Without apply it returns the edits it would make; pass apply true to write them all.
Returns an error when the project has no language server configured.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"file_path", "line", "character", "new_name"},
		Properties: map[string]ParameterSchema{
			"file_path": {
				Type:        "string",
				Description: "Path to the file, absolute or relative to the project",
			},
			"line":      {Type: "number", Description: "Line number, counting from 1"},
			"character": {Type: "number", Description: "Column number, counting from 1"},
			"new_name":  {Type: "string", Description: "The new symbol name"},
			"apply": {
				Type:        "boolean",
				Description: "Write the edits to disk; default false only previews them",
			},
		},
	},
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		filePath, _ := args["file_path"].(string)
		if strings.TrimSpace(filePath) == "" {
			return formatToolError(
				"RenameSymbol needs a file_path argument.",
				"the symbol is renamed from one file and position",
				"pass file_path as a string relative to the workspace root",
			), nil
		}
		line, lineOK := asInt(args["line"])
		character, characterOK := asInt(args["character"])
		if !lineOK || !characterOK || line < 1 || character < 1 {
			return formatToolError(
				"RenameSymbol needs a line and a character, both counting from 1.",
				"the symbol is renamed at one position",
				"pass line and character as whole numbers starting at 1",
			), nil
		}
		newName, _ := args["new_name"].(string)
		if strings.TrimSpace(newName) == "" {
			return formatToolError(
				"RenameSymbol needs a new_name argument.",
				"a rename needs the new symbol name",
				"pass new_name as a non-empty identifier",
			), nil
		}
		root := workspaceRoot()
		absolute := resolveToolPath(root, filePath)
		if _, err := os.Stat(absolute); err != nil {
			return formatToolError(
				"No such file: "+filePath,
				"there is no file at that path to rename a symbol from",
				"check the path with Glob or List and pass the path it returns",
			), nil
		}

		manager := getLspManager()
		running := 0
		if manager != nil {
			started, err := manager.EnsureStarted(root, absolute)
			if err != nil {
				return formatToolError(
					"The language server could not be started.",
					err.Error(),
					"check the lspServers configuration and retry",
				), nil
			}
			running = started
		}
		if running == 0 {
			return formatToolError(
				noLanguageServerGuidance,
				"renaming a symbol safely needs the language server's symbol index",
				"install the bundled LSP plugin, or edit the references returned by References by hand",
			), nil
		}
		port, ok := manager.(lspRenamePort)
		if !ok {
			return formatToolError(
				noLanguageServerGuidance,
				"this language server manager does not support rename",
				"install the bundled LSP plugin, or edit the references returned by References by hand",
			), nil
		}
		edit, err := port.RenameAt(absolute, line, character, newName)
		if err != nil {
			return formatToolError(
				"The language server did not answer the rename request.",
				err.Error(),
				"retry once, or edit the references returned by References by hand",
			), nil
		}
		if edit == nil || len(edit.Changes) == 0 {
			return fmt.Sprintf("No rename edits found for the symbol at %s:%d:%d. The language server may not be able to rename this symbol, or may still be indexing.", filePath, line, character), nil
		}

		uris := make([]string, 0, len(edit.Changes))
		total := 0
		for uri, edits := range edit.Changes {
			uris = append(uris, uri)
			total += len(edits)
		}
		sort.Strings(uris)

		apply, _ := args["apply"].(bool)
		if !apply {
			lines := []string{fmt.Sprintf("Rename preview for %q: %d edit(s) in %d file(s):", newName, total, len(uris))}
			shown := 0
			for _, uri := range uris {
				edits := sortedRenameEdits(edit.Changes[uri])
				for _, item := range edits {
					if shown >= maxRenamePreviewEdits {
						break
					}
					lines = append(lines, fmt.Sprintf("%s:%d:%d-%d:%d -> %s",
						describeLspURI(uri), item.StartLine+1, item.StartCharacter+1,
						item.EndLine+1, item.EndCharacter+1, item.NewText))
					shown++
				}
			}
			if total > shown {
				lines = append(lines, fmt.Sprintf("[showing %d of %d edits]", shown, total))
			}
			lines = append(lines, "Run RenameSymbol again with apply true to write these edits.")
			return strings.Join(lines, "\n"), nil
		}

		applied := 0
		for _, uri := range uris {
			localPath, err := renameFileURItoPath(uri)
			if err != nil {
				return formatToolError(
					"Cannot apply the rename to "+describeLspURI(uri)+".",
					err.Error(),
					"apply the edits manually with Edit",
				), nil
			}
			if !isWithinWorkspace(localPath, root) {
				return formatToolError(
					"Refusing to rename outside the workspace: "+localPath,
					"the language server returned an edit for a file outside the workspace root",
					"apply the edits manually with Edit",
				), nil
			}
			contentBytes, err := os.ReadFile(localPath)
			if err != nil {
				return formatToolError(
					"Cannot read "+localPath+" to apply the rename.",
					err.Error(),
					"check the file exists and retry",
				), nil
			}
			nextContent, err := applyRenameEdits(string(contentBytes), edit.Changes[uri])
			if err != nil {
				return formatToolError(
					"Cannot apply the rename edits to "+localPath+".",
					err.Error(),
					"apply the edits manually with Edit",
				), nil
			}
			snapshotBeforeWrite(localPath)
			written, err := WriteWorkspaceTextFile(context.Background(), localPath, nextContent, nil)
			if err != nil {
				return formatToolError(
					"Cannot write "+localPath+" for the rename.",
					err.Error(),
					"check the path with Glob or List and retry",
				), nil
			}
			MarkFileAsSeen(written.RealPath)
			retrieval.ScheduleFileRefresh(context.Background(), written.RealPath)
			applied += len(edit.Changes[uri])
		}
		return fmt.Sprintf("Renamed the symbol to %q: applied %d edit(s) in %d file(s).", newName, applied, len(uris)), nil
	},
}

func sortedRenameEdits(edits []lsp.LspTextEdit) []lsp.LspTextEdit {
	sorted := append([]lsp.LspTextEdit(nil), edits...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].StartLine != sorted[j].StartLine {
			return sorted[i].StartLine < sorted[j].StartLine
		}
		return sorted[i].StartCharacter < sorted[j].StartCharacter
	})
	return sorted
}

func renameFileURItoPath(uri string) (string, error) {
	parsed, err := url.Parse(uri)
	if err != nil {
		return "", err
	}
	if parsed.Scheme != "file" {
		return "", fmt.Errorf("unsupported URI scheme %q", parsed.Scheme)
	}
	if parsed.Host != "" && parsed.Host != "localhost" {
		// file://C:/... 的 host 是盘符，需要拼回路径。
		if runtime.GOOS == "windows" && len(parsed.Host) == 2 && parsed.Host[1] == ':' {
			return filepath.FromSlash(parsed.Host + parsed.Path), nil
		}
		return "", fmt.Errorf("file URI points at host %q", parsed.Host)
	}
	return filepath.FromSlash(parsed.Path), nil
}

// applyRenameEdits 把同一文件的替换从后往前写入，避免前面的编辑挪动后面的偏移。
func applyRenameEdits(content string, edits []lsp.LspTextEdit) (string, error) {
	type span struct {
		start int
		end   int
		text  string
	}
	spans := make([]span, 0, len(edits))
	for _, edit := range edits {
		start, err := lspOffset(content, edit.StartLine, edit.StartCharacter)
		if err != nil {
			return "", err
		}
		end, err := lspOffset(content, edit.EndLine, edit.EndCharacter)
		if err != nil {
			return "", err
		}
		if end < start {
			return "", fmt.Errorf("edit ends before it starts at line %d", edit.StartLine+1)
		}
		spans = append(spans, span{start: start, end: end, text: edit.NewText})
	}
	sort.SliceStable(spans, func(i, j int) bool { return spans[i].start > spans[j].start })
	for i := 1; i < len(spans); i++ {
		if spans[i].end > spans[i-1].start {
			return "", fmt.Errorf("rename edits overlap at byte %d", spans[i].end)
		}
	}
	for _, item := range spans {
		content = content[:item.start] + item.text + content[item.end:]
	}
	return content, nil
}

// lspOffset 把 0 计数的行与 UTF-16 码元列换算成字节偏移。
func lspOffset(content string, line, character int) (int, error) {
	lineStart := 0
	for current := 0; current < line; current++ {
		index := strings.IndexByte(content[lineStart:], '\n')
		if index < 0 {
			return 0, fmt.Errorf("line %d is past the end of the file", line+1)
		}
		lineStart += index + 1
	}
	lineEnd := len(content)
	if index := strings.IndexByte(content[lineStart:], '\n'); index >= 0 {
		lineEnd = lineStart + index
	}
	if lineEnd > lineStart && content[lineEnd-1] == '\r' {
		lineEnd--
	}
	units := 0
	for index, r := range content[lineStart:lineEnd] {
		if units >= character {
			return lineStart + index, nil
		}
		width := utf16.RuneLen(r)
		if width < 1 {
			width = 1
		}
		units += width
	}
	if character > units {
		return lineEnd, nil
	}
	return lineEnd, nil
}
