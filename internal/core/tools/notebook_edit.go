// NotebookEdit 工具：按 id 或 0-based 下标替换/插入/删除 Jupyter notebook 单元格，
// 不重写 notebook 其余部分；文件读写走工作区 helper 以兼容编辑器缓冲。
// 来源：core/tools/notebookEdit.ts
package tools

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/retrieval"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// NotebookEditArgs 是 NotebookEdit 的参数。
type NotebookEditArgs struct {
	Filepath  string   `json:"filepath"`
	EditMode  string   `json:"edit_mode,omitempty"`
	CellID    string   `json:"cell_id,omitempty"`
	CellIndex *float64 `json:"cell_index,omitempty"`
	NewSource *string  `json:"new_source,omitempty"`
	CellType  string   `json:"cell_type,omitempty"`
}

func notebookEditArgsFromMap(args map[string]any) NotebookEditArgs {
	out := NotebookEditArgs{}
	if v, ok := args["filepath"].(string); ok {
		out.Filepath = v
	}
	if v, ok := args["edit_mode"].(string); ok {
		out.EditMode = v
	}
	if v, ok := args["cell_id"].(string); ok {
		out.CellID = v
	}
	if v, ok := args["cell_index"].(float64); ok {
		out.CellIndex = &v
	}
	if v, ok := args["new_source"].(string); ok {
		out.NewSource = &v
	}
	if v, ok := args["cell_type"].(string); ok {
		out.CellType = v
	}
	return out
}

// sourceValue 保持 notebook 原有形态：字符串或逐行数组。
func notebookSourceValue(text string, like any) any {
	if _, isArray := like.([]any); !isArray {
		return text
	}
	lines := strings.Split(text, "\n")
	out := make([]any, 0, len(lines))
	for index, line := range lines {
		if index == len(lines)-1 {
			if line != "" {
				out = append(out, line)
			}
		} else {
			out = append(out, line+"\n")
		}
	}
	return out
}

func notebookLocateCell(cells []any, args NotebookEditArgs) (int, map[string]any, error) {
	if args.CellID != "" {
		for index, raw := range cells {
			cell, _ := raw.(map[string]any)
			if id, _ := cell["id"].(string); id == args.CellID {
				return index, cell, nil
			}
		}
		return 0, nil, util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
			fmt.Sprintf("No cell with id %s in %s.", args.CellID, args.Filepath),
			"the cell id does not match any cell in the notebook",
			fmt.Sprintf("read %s to see the current cell ids, or pass cell_index (0-based) instead", args.Filepath),
		))
	}
	if args.CellIndex != nil {
		idx := *args.CellIndex
		if idx != math.Trunc(idx) || idx < 0 || int(idx) >= len(cells) {
			suffix := "s"
			if len(cells) == 1 {
				suffix = ""
			}
			return 0, nil, util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
				fmt.Sprintf("Cell index %s is out of range for %s.", formatJSNumber(idx), args.Filepath),
				fmt.Sprintf("the notebook has %d cell%s, indexed from 0", len(cells), suffix),
				fmt.Sprintf("pass cell_index between 0 and %d", max(0, len(cells)-1)),
			))
		}
		cell, _ := cells[int(idx)].(map[string]any)
		return int(idx), cell, nil
	}
	return 0, nil, util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
		"NotebookEdit needs cell_id or cell_index for this edit.",
		"a replace or delete edit must name the cell to change",
		"pass cell_id from the notebook or cell_index (0-based)",
	))
}

func formatJSNumber(value float64) string {
	if value == math.Trunc(value) {
		return fmt.Sprintf("%d", int64(value))
	}
	return fmt.Sprintf("%g", value)
}

func notebookAssertCellType(value string) (string, error) {
	if value != "code" && value != "markdown" {
		return "", util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
			fmt.Sprintf("Unsupported notebook cell type: %s. Use code or markdown.", value),
			"a notebook cell is either code or markdown",
			`pass cell_type as "code" or "markdown"`,
		))
	}
	return value, nil
}

func notebookNewCell(args NotebookEditArgs, text string, notebookUsesIDs bool) (map[string]any, error) {
	cellTypeInput := args.CellType
	if cellTypeInput == "" {
		cellTypeInput = "code"
	}
	cellType, err := notebookAssertCellType(cellTypeInput)
	if err != nil {
		return nil, err
	}
	cell := map[string]any{
		"cell_type": cellType,
		"metadata":  map[string]any{},
		"source":    text,
	}
	if cellType == "code" {
		cell["execution_count"] = nil
		cell["outputs"] = []any{}
	}
	if notebookUsesIDs {
		buf := make([]byte, 4)
		if _, err := rand.Read(buf); err != nil {
			for i := range buf {
				buf[i] = byte(i * 37)
			}
		}
		cell["id"] = hex.EncodeToString(buf)[:8]
	}
	return cell, nil
}

// notebookEditTool 是 NotebookEdit 工具。
var notebookEditTool = Tool{
	Name:        "NotebookEdit",
	DisplayName: "Notebook Edit",
	Description: "Edit one cell of a Jupyter notebook (.ipynb). Choose replace (default), insert or delete; name the cell by its id or by its 0-based index. A code cell's stale outputs and execution_count are cleared when its source is replaced, and an inserted cell gets an id when the notebook uses them. The rest of the notebook is preserved as-is.",
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"filepath"},
		Properties: map[string]ParameterSchema{
			"filepath":   {Type: "string", Description: "The .ipynb file to edit"},
			"edit_mode":  {Type: "string", Description: "replace (default), insert or delete"},
			"cell_id":    {Type: "string", Description: "The id of the target cell"},
			"cell_index": {Type: "number", Description: "The 0-based index of the target cell"},
			"new_source": {Type: "string", Description: "The new cell source for replace or insert"},
			"cell_type":  {Type: "string", Description: "code or markdown; defaults to the target cell's type"},
		},
	},
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		restored, err := util.RestoreRedactedSecretsForWrite(args)
		if err != nil {
			return PreprocessToolCallResult{}, err
		}
		restoredMap, _ := restored.(map[string]any)
		parsed := notebookEditArgsFromMap(restoredMap)
		mode := parsed.EditMode
		if mode == "" {
			mode = "replace"
		}
		target := parsed.Filepath
		if target == "" {
			target = "the notebook"
		}
		return PreprocessToolCallResult{
			Args:    restoredMap,
			Preview: []ToolCallPreview{{Type: "text", Content: fmt.Sprintf("Will %s a cell in %s", mode, target)}},
		}, nil
	},
	Run: func(rawArgs map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		ctx := context.Background()
		if runCtx != nil && runCtx.Signal != nil {
			ctx = runCtx.Signal
		}
		restored, err := util.RestoreRedactedSecretsForWrite(rawArgs)
		if err != nil {
			return nil, err
		}
		argsMap, _ := restored.(map[string]any)
		args := notebookEditArgsFromMap(argsMap)
		mode := args.EditMode
		if mode == "" {
			mode = "replace"
		}
		if mode != "replace" && mode != "insert" && mode != "delete" {
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
				fmt.Sprintf("Unknown notebook edit mode: %s.", args.EditMode),
				"edit_mode selects one of three operations",
				`pass edit_mode as "replace", "insert" or "delete"`,
			))
		}
		if mode != "delete" && args.NewSource == nil {
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
				fmt.Sprintf("%s needs new_source.", mode),
				"the new cell text is missing",
				"pass new_source as a string with the cell text",
			))
		}

		file, err := ReadWorkspaceTextFile(ctx, args.Filepath)
		if err != nil {
			return nil, err
		}
		var notebook map[string]any
		if err := json.Unmarshal([]byte(file.Content), &notebook); err != nil || notebook == nil {
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
				fmt.Sprintf("%s is not a JSON notebook.", args.Filepath),
				"NotebookEdit reads and writes the JSON body of an .ipynb file",
				"check the path with Glob; for a non-notebook file use Read or Edit",
			))
		}
		cellsRaw, ok := notebook["cells"].([]any)
		if !ok {
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
				fmt.Sprintf("%s has no cells array.", args.Filepath),
				"a notebook must hold a cells array to edit",
				"check that the file is a valid .ipynb notebook, or edit it as text with Read and Edit",
			))
		}
		cells := cellsRaw
		notebookUsesIDs := false
		for _, raw := range cells {
			cell, _ := raw.(map[string]any)
			if _, ok := cell["id"].(string); ok {
				notebookUsesIDs = true
				break
			}
		}

		var summary string
		if mode == "insert" {
			text := ""
			if args.NewSource != nil {
				text = *args.NewSource
			}
			cell, err := notebookNewCell(args, text, notebookUsesIDs)
			if err != nil {
				return nil, err
			}
			at := len(cells)
			if args.CellIndex != nil {
				idx := *args.CellIndex
				if idx != math.Trunc(idx) || idx < 0 || int(idx) > len(cells) {
					return nil, util.NewTntError(util.TntErrorReasonUnspecified, formatToolError(
						fmt.Sprintf("Insert index %s is out of range for %s.", formatJSNumber(idx), args.Filepath),
						fmt.Sprintf("an insert may land from 0 through %d, after the last cell", len(cells)),
						fmt.Sprintf("pass cell_index between 0 and %d", len(cells)),
					))
				}
				at = int(idx)
			} else if args.CellID != "" {
				index, _, err := notebookLocateCell(cells, args)
				if err != nil {
					return nil, err
				}
				at = index + 1
			}
			cells = append(cells, nil)
			copy(cells[at+1:], cells[at:])
			cells[at] = cell
			notebook["cells"] = cells
			summary = fmt.Sprintf("Inserted a %s cell at index %d in %s.", cell["cell_type"], at, args.Filepath)
		} else {
			index, cell, err := notebookLocateCell(cells, args)
			if err != nil {
				return nil, err
			}
			if mode == "delete" {
				cells = append(cells[:index], cells[index+1:]...)
				notebook["cells"] = cells
				summary = fmt.Sprintf("Deleted cell %d from %s.", index, args.Filepath)
			} else {
				text := ""
				if args.NewSource != nil {
					text = *args.NewSource
				}
				cellTypeInput := args.CellType
				if cellTypeInput == "" {
					cellTypeInput, _ = cell["cell_type"].(string)
				}
				if cellTypeInput == "" {
					cellTypeInput = "code"
				}
				cellType, err := notebookAssertCellType(cellTypeInput)
				if err != nil {
					return nil, err
				}
				cell["source"] = notebookSourceValue(text, cell["source"])
				cell["cell_type"] = cellType
				if cellType == "code" {
					cell["execution_count"] = nil
					cell["outputs"] = []any{}
				} else {
					delete(cell, "outputs")
					delete(cell, "execution_count")
				}
				summary = fmt.Sprintf("Replaced cell %d (%s) in %s.", index, cellType, args.Filepath)
			}
		}

		snapshotBeforeWrite(args.Filepath)
		var encoded bytes.Buffer
		encoder := json.NewEncoder(&encoded)
		encoder.SetEscapeHTML(false)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(notebook); err != nil {
			return nil, err
		}
		written, err := WriteWorkspaceTextFile(ctx, args.Filepath, encoded.String(), nil)
		if err != nil {
			return nil, err
		}
		markFileAsSeen(written.RealPath)
		retrieval.ScheduleFileRefresh(ctx, written.RealPath)
		return summary, nil
	},
}

var _ = context.Background
