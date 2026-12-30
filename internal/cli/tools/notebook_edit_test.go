// 文件用途：NotebookEdit 工具测试：替换（清空陈旧输出）、按 id 替换并改类型、插入代码/Markdown
// 单元格、按 id 删除、非 JSON 拒绝、参数缺失/越界拒绝与预览。
//
// 来源：extensions/cli/src/tools/notebookEdit.test.ts
package tools_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func t247SampleNotebook() map[string]any {
	return map[string]any{
		"nbformat":       4,
		"nbformat_minor": 5,
		"metadata":       map[string]any{},
		"cells": []any{
			map[string]any{
				"id":              "a",
				"cell_type":       "code",
				"metadata":        map[string]any{},
				"source":          []any{"print(1)\n"},
				"outputs":         []any{map[string]any{"output_type": "stream", "text": []any{"1\n"}}},
				"execution_count": 1,
			},
			map[string]any{
				"id":        "b",
				"cell_type": "markdown",
				"metadata":  map[string]any{},
				"source":    "# Title",
			},
			map[string]any{
				"id":              "c",
				"cell_type":       "code",
				"metadata":        map[string]any{},
				"source":          "x = 2",
				"outputs":         []any{},
				"execution_count": 2,
			},
		},
	}
}

func t247NotebookSetup(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "notebook.ipynb")
	encoded, err := json.Marshal(t247SampleNotebook())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func t247ReadNotebook(t *testing.T, file string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var notebook map[string]any
	if err := json.Unmarshal(raw, &notebook); err != nil {
		t.Fatal(err)
	}
	return notebook
}

func t247Cell(t *testing.T, notebook map[string]any, index int) map[string]any {
	t.Helper()
	cells, _ := notebook["cells"].([]any)
	cell, _ := cells[index].(map[string]any)
	return cell
}

func TestT247NotebookEdit(t *testing.T) {
	tool := t247FindTool(t, "NotebookEdit")

	t.Run("replaces a cell's source, clears stale outputs and keeps the line shape", func(t *testing.T) {
		file := t247NotebookSetup(t)
		result, err := tool.Run(map[string]any{"filepath": file, "cell_index": float64(0), "new_source": "print(2)\n"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(tools.ToolResultContent(result), "Replaced cell 0 (code)") {
			t.Fatalf("result = %q", tools.ToolResultContent(result))
		}
		notebook := t247ReadNotebook(t, file)
		cell := t247Cell(t, notebook, 0)
		source, _ := cell["source"].([]any)
		if len(source) != 1 || source[0] != "print(2)\n" {
			t.Fatalf("source = %#v", cell["source"])
		}
		if outputs, _ := cell["outputs"].([]any); len(outputs) != 0 {
			t.Fatalf("outputs = %#v", cell["outputs"])
		}
		if cell["execution_count"] != nil {
			t.Fatalf("execution_count = %#v, want nil", cell["execution_count"])
		}
		if t247Cell(t, notebook, 1)["source"] != "# Title" {
			t.Fatalf("sibling cell changed: %#v", t247Cell(t, notebook, 1)["source"])
		}
	})

	t.Run("finds a cell by id and replaces its type", func(t *testing.T) {
		file := t247NotebookSetup(t)
		if _, err := tool.Run(map[string]any{"filepath": file, "cell_id": "b", "cell_type": "code", "new_source": "y = 3"}, nil); err != nil {
			t.Fatal(err)
		}
		cell := t247Cell(t, t247ReadNotebook(t, file), 1)
		if cell["cell_type"] != "code" || cell["source"] != "y = 3" {
			t.Fatalf("cell = %#v", cell)
		}
		if outputs, _ := cell["outputs"].([]any); len(outputs) != 0 {
			t.Fatalf("outputs = %#v", cell["outputs"])
		}
		if cell["execution_count"] != nil {
			t.Fatalf("execution_count = %#v, want nil", cell["execution_count"])
		}
	})

	t.Run("inserts a code cell at an index and gives it an id", func(t *testing.T) {
		file := t247NotebookSetup(t)
		if _, err := tool.Run(map[string]any{"filepath": file, "edit_mode": "insert", "cell_index": float64(1), "new_source": "z = 4"}, nil); err != nil {
			t.Fatal(err)
		}
		notebook := t247ReadNotebook(t, file)
		cells, _ := notebook["cells"].([]any)
		if len(cells) != 4 {
			t.Fatalf("cells = %d, want 4", len(cells))
		}
		cell := t247Cell(t, notebook, 1)
		if cell["source"] != "z = 4" {
			t.Fatalf("source = %#v", cell["source"])
		}
		if outputs, _ := cell["outputs"].([]any); len(outputs) != 0 {
			t.Fatalf("outputs = %#v", cell["outputs"])
		}
		id, _ := cell["id"].(string)
		if id == "" {
			t.Fatalf("id = %#v", cell["id"])
		}
	})

	t.Run("inserts a markdown cell without code-only fields", func(t *testing.T) {
		file := t247NotebookSetup(t)
		if _, err := tool.Run(map[string]any{"filepath": file, "edit_mode": "insert", "cell_index": float64(2), "cell_type": "markdown", "new_source": "## Notes"}, nil); err != nil {
			t.Fatal(err)
		}
		cell := t247Cell(t, t247ReadNotebook(t, file), 2)
		if cell["cell_type"] != "markdown" {
			t.Fatalf("cell_type = %#v", cell["cell_type"])
		}
		if _, present := cell["outputs"]; present {
			t.Fatalf("outputs should be absent: %#v", cell["outputs"])
		}
		if _, present := cell["execution_count"]; present {
			t.Fatalf("execution_count should be absent: %#v", cell["execution_count"])
		}
	})

	t.Run("deletes a cell by id", func(t *testing.T) {
		file := t247NotebookSetup(t)
		if _, err := tool.Run(map[string]any{"filepath": file, "edit_mode": "delete", "cell_id": "b"}, nil); err != nil {
			t.Fatal(err)
		}
		cells, _ := t247ReadNotebook(t, file)["cells"].([]any)
		ids := []string{}
		for _, raw := range cells {
			cell, _ := raw.(map[string]any)
			id, _ := cell["id"].(string)
			ids = append(ids, id)
		}
		if len(ids) != 2 || ids[0] != "a" || ids[1] != "c" {
			t.Fatalf("ids = %v", ids)
		}
	})

	t.Run("refuses a notebook that is not JSON", func(t *testing.T) {
		file := t247NotebookSetup(t)
		if err := os.WriteFile(file, []byte("not a notebook"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := tool.Run(map[string]any{"filepath": file, "cell_index": float64(0), "new_source": "x"}, nil)
		if err == nil || !strings.Contains(err.Error(), "not a JSON notebook") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("refuses a missing selector, an out-of-range index and a missing source", func(t *testing.T) {
		file := t247NotebookSetup(t)
		if _, err := tool.Run(map[string]any{"filepath": file, "new_source": "x"}, nil); err == nil || !strings.Contains(err.Error(), "needs cell_id or cell_index") {
			t.Fatalf("missing selector err = %v", err)
		}
		if _, err := tool.Run(map[string]any{"filepath": file, "cell_index": float64(9), "new_source": "x"}, nil); err == nil || !strings.Contains(err.Error(), "out of range") {
			t.Fatalf("out of range err = %v", err)
		}
		if _, err := tool.Run(map[string]any{"filepath": file, "cell_index": float64(0)}, nil); err == nil || !strings.Contains(err.Error(), "needs new_source") {
			t.Fatalf("missing source err = %v", err)
		}
	})

	t.Run("previews the edit", func(t *testing.T) {
		file := t247NotebookSetup(t)
		processed := t247Preprocess(t, tool, map[string]any{"filepath": file, "cell_index": float64(0), "new_source": "x"})
		encoded, _ := json.Marshal(processed.Preview)
		if !strings.Contains(string(encoded), "notebook.ipynb") {
			t.Fatalf("preview = %s", encoded)
		}
	})
}
