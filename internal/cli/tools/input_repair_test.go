// 文件用途：工具输入修复测试：字符串转数字/布尔、JSON 字符串解析、单值包数组、可选标记、
// Markdown 链接解包、空值清理、数组对象内修复、别名规范化、offset/limit 转换。
//
// 来源：extensions/cli/src/tools/inputRepair.test.ts
package tools_test

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func t247RepairSchema() tools.ToolParametersSchema {
	return tools.ToolParametersSchema{
		Type:     "object",
		Required: []string{"filepath"},
		Properties: map[string]tools.ParameterSchema{
			"filepath":   {Type: "string", Description: "path"},
			"start_line": {Type: "number", Description: "first line"},
			"end_line":   {Type: "number", Description: "last line"},
			"recursive":  {Type: "boolean", Description: "recurse"},
			"paths": {
				Type: "array", Description: "paths",
				Items: &tools.ParameterSchemaItems{Type: "string"},
			},
			"options": {Type: "object", Description: "options"},
			"edits": {
				Type: "array", Description: "edits",
				Items: &tools.ParameterSchemaItems{
					Type: "object",
					Properties: map[string]tools.ParameterSchema{
						"old_string":  {Type: "string", Description: "old"},
						"new_string":  {Type: "string", Description: "new"},
						"replace_all": {Type: "boolean", Description: "all"},
					},
				},
			},
		},
	}
}

func t247Rules(notes []tools.RepairNote) []string {
	rules := make([]string, 0, len(notes))
	for _, note := range notes {
		rules = append(rules, note.Rule)
	}
	return rules
}

func TestT247RepairToolInput(t *testing.T) {
	schema := t247RepairSchema()

	t.Run("coerces numeric strings for number fields", func(t *testing.T) {
		repaired := tools.RepairToolInput(map[string]any{
			"filepath": "a.ts", "start_line": "10", "end_line": "20",
		}, schema)
		if repaired.Input["start_line"] != float64(10) || repaired.Input["end_line"] != float64(20) {
			t.Fatalf("got %#v", repaired.Input)
		}
		want := []string{"coerceStringToNumber", "coerceStringToNumber"}
		if !reflect.DeepEqual(t247Rules(repaired.Repairs), want) {
			t.Fatalf("rules = %v, want %v", t247Rules(repaired.Repairs), want)
		}
	})

	t.Run("leaves a non-integer string for an integer-only value alone", func(t *testing.T) {
		integerSchema := tools.ToolParametersSchema{
			Type: "object",
			Properties: map[string]tools.ParameterSchema{
				"count": {Type: "integer", Description: "count"},
			},
		}
		repaired := tools.RepairToolInput(map[string]any{"count": "3.5"}, integerSchema)
		if repaired.Input["count"] != "3.5" || len(repaired.Repairs) != 0 {
			t.Fatalf("got %#v, repairs %#v", repaired.Input, repaired.Repairs)
		}
	})

	t.Run("coerces boolean strings", func(t *testing.T) {
		repaired := tools.RepairToolInput(map[string]any{"filepath": "a.ts", "recursive": "true"}, schema)
		if repaired.Input["recursive"] != true {
			t.Fatalf("got %#v", repaired.Input["recursive"])
		}
		if repaired.Repairs[0].Rule != "coerceStringToBoolean" {
			t.Fatalf("rule = %q", repaired.Repairs[0].Rule)
		}
	})

	t.Run("parses a JSON string sent for an array or object field", func(t *testing.T) {
		array := tools.RepairToolInput(map[string]any{"filepath": "a.ts", "paths": `["a.ts","b.ts"]`}, schema)
		if !reflect.DeepEqual(array.Input["paths"], []any{"a.ts", "b.ts"}) {
			t.Fatalf("paths = %#v", array.Input["paths"])
		}
		if array.Repairs[0].Rule != "parseJsonStringifiedArray" {
			t.Fatalf("rule = %q", array.Repairs[0].Rule)
		}

		object := tools.RepairToolInput(map[string]any{"filepath": "a.ts", "options": `{"follow":true}`}, schema)
		if !reflect.DeepEqual(object.Input["options"], map[string]any{"follow": true}) {
			t.Fatalf("options = %#v", object.Input["options"])
		}
		if object.Repairs[0].Rule != "parseJsonStringifiedObject" {
			t.Fatalf("rule = %q", object.Repairs[0].Rule)
		}
	})

	t.Run("wraps a bare value sent for an array field", func(t *testing.T) {
		repaired := tools.RepairToolInput(map[string]any{"filepath": "a.ts", "paths": "a.ts"}, schema)
		if !reflect.DeepEqual(repaired.Input["paths"], []any{"a.ts"}) {
			t.Fatalf("paths = %#v", repaired.Input["paths"])
		}
		if repaired.Repairs[0].Rule != "wrapBareScalarAsArray" {
			t.Fatalf("rule = %q", repaired.Repairs[0].Rule)
		}
	})

	t.Run("strips a trailing ? from a known key", func(t *testing.T) {
		repaired := tools.RepairToolInput(map[string]any{"filepath": "a.ts", "start_line?": 3}, schema)
		if repaired.Input["start_line"] != 3 {
			t.Fatalf("start_line = %#v", repaired.Input["start_line"])
		}
		if _, present := repaired.Input["start_line?"]; present {
			t.Fatal("start_line? should be removed")
		}
		if repaired.Repairs[0].Rule != "stripOptionalMarkerFromKey" {
			t.Fatalf("rule = %q", repaired.Repairs[0].Rule)
		}
	})

	t.Run("unwraps a markdown link in a path-like field", func(t *testing.T) {
		repaired := tools.RepairToolInput(map[string]any{"filepath": "[a.ts](src/a.ts)"}, schema)
		if repaired.Input["filepath"] != "src/a.ts" {
			t.Fatalf("filepath = %#v", repaired.Input["filepath"])
		}
		if repaired.Repairs[0].Rule != "stripMarkdownLinkFromPath" {
			t.Fatalf("rule = %q", repaired.Repairs[0].Rule)
		}
	})

	t.Run("does not unwrap markdown in a non-path field", func(t *testing.T) {
		textSchema := tools.ToolParametersSchema{
			Type: "object",
			Properties: map[string]tools.ParameterSchema{
				"text": {Type: "string", Description: "text"},
			},
		}
		repaired := tools.RepairToolInput(map[string]any{"text": "[label](target)"}, textSchema)
		if repaired.Input["text"] != "[label](target)" || len(repaired.Repairs) != 0 {
			t.Fatalf("got %#v, repairs %#v", repaired.Input, repaired.Repairs)
		}
	})

	t.Run("drops null and undefined optional fields", func(t *testing.T) {
		repaired := tools.RepairToolInput(map[string]any{"filepath": "a.ts", "start_line": nil, "end_line": nil}, schema)
		if !reflect.DeepEqual(repaired.Input, map[string]any{"filepath": "a.ts"}) {
			t.Fatalf("input = %#v", repaired.Input)
		}
		want := []string{"dropNullOrUndefinedField", "dropNullOrUndefinedField"}
		if !reflect.DeepEqual(t247Rules(repaired.Repairs), want) {
			t.Fatalf("rules = %v, want %v", t247Rules(repaired.Repairs), want)
		}
	})

	t.Run("drops an empty object placeholder for an optional object field", func(t *testing.T) {
		repaired := tools.RepairToolInput(map[string]any{"filepath": "a.ts", "options": map[string]any{}}, schema)
		if _, present := repaired.Input["options"]; present {
			t.Fatal("options should be dropped")
		}
		if repaired.Repairs[0].Rule != "dropEmptyObjectPlaceholder" {
			t.Fatalf("rule = %q", repaired.Repairs[0].Rule)
		}
	})

	t.Run("repairs values inside an array of objects", func(t *testing.T) {
		repaired := tools.RepairToolInput(map[string]any{
			"filepath": "a.ts",
			"edits":    []any{map[string]any{"old_string": "a", "replace_all": "true"}},
		}, schema)
		edits, _ := repaired.Input["edits"].([]any)
		first, _ := edits[0].(map[string]any)
		if first["replace_all"] != true {
			t.Fatalf("replace_all = %#v", first["replace_all"])
		}
		if repaired.Repairs[0].Key != "edits[0].replace_all" {
			t.Fatalf("key = %q", repaired.Repairs[0].Key)
		}
		if repaired.Repairs[0].Rule != "coerceStringToBoolean" {
			t.Fatalf("rule = %q", repaired.Repairs[0].Rule)
		}
	})

	t.Run("renames a known path alias to the schema's field", func(t *testing.T) {
		repaired := tools.RepairToolInput(map[string]any{"file_path": "a.ts"}, schema)
		if !reflect.DeepEqual(repaired.Input, map[string]any{"filepath": "a.ts"}) {
			t.Fatalf("input = %#v", repaired.Input)
		}
		if repaired.Repairs[0].Rule != "canonicalizeKnownAlias" {
			t.Fatalf("rule = %q", repaired.Repairs[0].Rule)
		}
	})

	t.Run("renames known aliases inside an array of edit objects", func(t *testing.T) {
		repaired := tools.RepairToolInput(map[string]any{
			"filepath": "a.ts",
			"edits":    []any{map[string]any{"oldString": "a", "newString": "b", "replaceAll": "true"}},
		}, schema)
		edits, _ := repaired.Input["edits"].([]any)
		first, _ := edits[0].(map[string]any)
		if first["old_string"] != "a" || first["new_string"] != "b" || first["replace_all"] != true {
			t.Fatalf("edited = %#v", first)
		}
		found := false
		for _, note := range repaired.Repairs {
			if note.Rule == "canonicalizeKnownAlias" {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected a canonicalizeKnownAlias repair, got %#v", repaired.Repairs)
		}
	})

	t.Run("keeps the explicit canonical field and ignores a duplicate alias", func(t *testing.T) {
		repaired := tools.RepairToolInput(map[string]any{"filepath": "canonical.ts", "file_path": "alias.ts"}, schema)
		if repaired.Input["filepath"] != "canonical.ts" {
			t.Fatalf("filepath = %#v", repaired.Input["filepath"])
		}
		if _, present := repaired.Input["file_path"]; present {
			t.Fatal("file_path should be removed")
		}
	})

	t.Run("converts Claude Code's offset and limit to a one-based line range", func(t *testing.T) {
		repaired := tools.RepairToolInput(map[string]any{"file_path": "a.ts", "offset": 9, "limit": 20}, schema)
		want := map[string]any{"filepath": "a.ts", "start_line": float64(9), "end_line": float64(28)}
		if !reflect.DeepEqual(repaired.Input, want) {
			t.Fatalf("input = %#v, want %#v", repaired.Input, want)
		}
		found := false
		for _, note := range repaired.Repairs {
			if note.Rule == "convertOffsetLimitToLineRange" {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected convertOffsetLimitToLineRange, got %#v", repaired.Repairs)
		}
	})

	t.Run("keeps an explicit line range and drops duplicate pagination aliases", func(t *testing.T) {
		repaired := tools.RepairToolInput(map[string]any{
			"filepath": "a.ts", "start_line": 3, "end_line": 7, "offset": 9, "limit": 20,
		}, schema)
		want := map[string]any{"filepath": "a.ts", "start_line": 3, "end_line": 7}
		if !reflect.DeepEqual(repaired.Input, want) {
			t.Fatalf("input = %#v, want %#v", repaired.Input, want)
		}
	})

	t.Run("does not rename an unknown near-miss key", func(t *testing.T) {
		repaired := tools.RepairToolInput(map[string]any{"fliepath": "a.ts"}, schema)
		if !reflect.DeepEqual(repaired.Input, map[string]any{"fliepath": "a.ts"}) || len(repaired.Repairs) != 0 {
			t.Fatalf("got %#v, repairs %#v", repaired.Input, repaired.Repairs)
		}
	})

	t.Run("leaves a valid call untouched and does not mutate the input", func(t *testing.T) {
		input := map[string]any{"filepath": "a.ts", "start_line": 1, "recursive": true}
		repaired := tools.RepairToolInput(input, schema)
		if !reflect.DeepEqual(repaired.Input, input) || len(repaired.Repairs) != 0 {
			t.Fatalf("got %#v, repairs %#v", repaired.Input, repaired.Repairs)
		}
		if !reflect.DeepEqual(input, map[string]any{"filepath": "a.ts", "start_line": 1, "recursive": true}) {
			t.Fatalf("input was mutated: %#v", input)
		}
	})
}
