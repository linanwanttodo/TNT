// 工具参数恢复测试：错误形状参数在校验前被修复，无法修复时给出下一步。
// 来源：core/tools/toolRecovery.vitest.ts
package tools

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

func makeCall(name string, args map[string]any) ToolCall {
	encoded, _ := json.Marshal(args)
	return ToolCall{
		ID:           "call_1",
		Name:         name,
		Arguments:    args,
		ArgumentsStr: string(encoded),
	}
}

func demo(t *testing.T, parameters ToolParametersSchema, run func(map[string]any, *ToolRunContext) (ToolRunResult, error)) Tool {
	t.Helper()
	return Tool{
		Name:          "Demo",
		DisplayName:   "Demo",
		Description:   "a tool used only by these assertions",
		Parameters:    parameters,
		IsBuiltIn:     true,
		Interruptible: ToolInterruptibilityNever,
		Run:           run,
	}
}

// normalized 修复输入后断言能通过校验，并返回修复后的输入。
func normalized(t *testing.T, tool Tool, args map[string]any) map[string]any {
	t.Helper()
	repaired := RepairToolInput(args, tool.Parameters)
	nextCall := makeCall(tool.Name, repaired.Input)
	if err := ValidateToolCallArgs(nextCall, tool); err != nil {
		t.Fatalf("validateToolCallArgs unexpected error: %v", err)
	}
	return repaired.Input
}

func assertField(t *testing.T, input map[string]any, key string, want any) {
	t.Helper()
	got, ok := input[key]
	if !ok {
		t.Fatalf("missing field %q in %v", key, input)
	}
	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("field %q = %s, want %s", key, gotJSON, wantJSON)
	}
}

func TestToolRecoveryRepairsReadArgumentsBeforeValidation(t *testing.T) {
	repaired := normalized(t, readFileTool, map[string]any{
		"file_path": "[src/a.ts](src/a.ts)",
		"startLine": "10",
		"endLine":   "20",
	})
	assertField(t, repaired, "filepath", "src/a.ts")
	assertField(t, repaired, "start_line", 10)
	assertField(t, repaired, "end_line", 20)
}

func TestToolRecoveryRepairsEditArguments(t *testing.T) {
	repaired := normalized(t, *editTool, map[string]any{
		"filePath":   "src/a.ts",
		"oldText":    "before",
		"newText":    "after",
		"replaceAll": "true",
	})
	assertField(t, repaired, "file_path", "src/a.ts")
	assertField(t, repaired, "old_string", "before")
	assertField(t, repaired, "new_string", "after")
	assertField(t, repaired, "replace_all", true)
	if len(repaired) != 4 {
		t.Fatalf("repaired input has %d fields, want 4: %v", len(repaired), repaired)
	}
}

func TestToolRecoveryRepairsWriteArguments(t *testing.T) {
	repaired := normalized(t, *writeFileTool, map[string]any{
		"filePath": "package.json",
		"contents": map[string]any{"name": "demo"},
	})
	assertField(t, repaired, "filepath", "package.json")
	assertField(t, repaired, "content", `{"name":"demo"}`)
	if len(repaired) != 2 {
		t.Fatalf("repaired input has %d fields, want 2: %v", len(repaired), repaired)
	}
}

func TestToolRecoveryRepairsDeleteAndListArguments(t *testing.T) {
	removed := normalized(t, *DeleteFileTool, map[string]any{
		"file_path": "tmp/output.txt",
		"recursive": 1,
	})
	assertField(t, removed, "filepath", "tmp/output.txt")
	assertField(t, removed, "recursive", true)

	listed := normalized(t, *ListFilesTool, map[string]any{"directory": []any{"src"}})
	if len(listed) != 1 {
		t.Fatalf("listed = %v", listed)
	}
	assertField(t, listed, "dirpath", "src")
}

// recoveryGlobTool 镜像 globFiles.ts 的 Glob 工具参数 schema。
// shortcut: core/tools/globFiles.ts（batch 11.2）尚未落盘；落盘后改用 globFilesTool。
var recoveryGlobTool = Tool{
	Name:        "Glob",
	DisplayName: "Glob",
	Description: "Find files by name pattern at any depth",
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"pattern"},
		Properties: map[string]ParameterSchema{
			"pattern":    {Type: "string", Description: "File name pattern to match"},
			"path":       {Type: "string", Description: "Directory to search under"},
			"head_limit": {Type: "number", Description: "Maximum number of paths to return"},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	Run:           func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) { return "", nil },
}

func TestToolRecoveryRepairsGlobAndSearchArguments(t *testing.T) {
	globbed := normalized(t, recoveryGlobTool, map[string]any{
		"pattern":   []any{"**/*.ts"},
		"headLimit": "25",
	})
	assertField(t, globbed, "pattern", "**/*.ts")
	assertField(t, globbed, "head_limit", 25)

	searched := normalized(t, searchCodeTool, map[string]any{
		"pattern":     "createServer",
		"filePattern": "*.ts",
		"headLimit":   "10",
	})
	assertField(t, searched, "pattern", "createServer")
	assertField(t, searched, "file_pattern", "*.ts")
	assertField(t, searched, "head_limit", 10)
}

func TestToolRecoveryRepairsNestedAliasesInMultiEdit(t *testing.T) {
	repaired := normalized(t, multiEditTool, map[string]any{
		"filePath": "src/a.ts",
		"edits": []any{
			map[string]any{
				"oldString":  "one",
				"newString":  "two",
				"replaceAll": "1",
			},
		},
	})
	edits, ok := repaired["edits"].([]any)
	if !ok || len(edits) != 1 {
		t.Fatalf("edits = %v", repaired["edits"])
	}
	edit, _ := edits[0].(map[string]any)
	assertField(t, edit, "old_string", "one")
	assertField(t, edit, "new_string", "two")
	assertField(t, edit, "replace_all", true)
	if len(edit) != 3 {
		t.Fatalf("edit = %v, want 3 fields", edit)
	}
}

func TestToolRecoveryExecutesToolWithWrongShapedArguments(t *testing.T) {
	tool := demo(t, ToolParametersSchema{
		Type:     "object",
		Required: []string{"filepath", "paths", "count"},
		Properties: map[string]ParameterSchema{
			"filepath": {Type: "string", Description: ""},
			"paths":    {Type: "array", Description: "", Items: &ParameterSchemaItems{Type: "string"}},
			"count":    {Type: "number", Description: ""},
			"dry_run":  {Type: "boolean", Description: ""},
			"options":  {Type: "object", Description: ""},
		},
	}, func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		encoded, _ := json.Marshal(args)
		return string(encoded), nil
	})

	repaired := normalized(t, tool, map[string]any{
		"file_path": "src/a.ts",
		"paths":     "src/b.ts",
		"count":     "3",
		"dryRun":    0,
		"options":   `{"follow":true}`,
	})
	result, err := tool.Run(repaired, nil)
	if err != nil {
		t.Fatalf("run err = %v", err)
	}
	text := ToolResultContent(result)
	var parsed map[string]any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		t.Fatalf("invalid output JSON %q: %v", text, err)
	}
	want := map[string]any{
		"filepath": "src/a.ts",
		"paths":    []any{"src/b.ts"},
		"count":    float64(3),
		"dry_run":  false,
		"options":  map[string]any{"follow": true},
	}
	gotJSON, _ := json.Marshal(parsed)
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("result = %s, want %s", gotJSON, wantJSON)
	}
}

func TestToolRecoveryNamesNextStepWhenShapeCannotBeRepaired(t *testing.T) {
	tool := demo(t, ToolParametersSchema{
		Type:     "object",
		Required: []string{"filepath"},
		Properties: map[string]ParameterSchema{
			"filepath": {Type: "string", Description: ""},
			"count":    {Type: "number", Description: ""},
		},
	}, func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		return "ok", nil
	})
	err := ValidateToolCallArgs(makeCall("Demo", map[string]any{"count": "not a number"}), tool)
	if err == nil {
		t.Fatal("expected validation error")
	}
	pattern := regexp.MustCompile(`"filepath": required by this tool and not sent[\s\S]*"count": expected a number, got string[\s\S]*Next step: fix the fields named above`)
	if !pattern.MatchString(err.Error()) {
		t.Fatalf("error = %q", err.Error())
	}
	if !strings.Contains(err.Error(), "Invalid arguments for tool \"Demo\"") {
		t.Fatalf("error = %q", err.Error())
	}
}
