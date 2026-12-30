// 工具参数解析与校验测试，逐条对应 TS 的 parseArgs.vitest.ts。
// 来源：core/tools/parseArgs.vitest.ts
package tools

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func mustToolCall(arguments string) *core.ToolCallDelta {
	return &core.ToolCallDelta{
		ID: "1",
		Function: &core.ToolCallFunction{
			Name:      "testFunction",
			Arguments: arguments,
		},
	}
}

func TestSafeParseToolCallArgs(t *testing.T) {
	cases := []struct {
		name string
		call *core.ToolCallDelta
		want map[string]any
	}{
		{
			name: "parses valid JSON arguments",
			call: mustToolCall(`{"name": "test", "value": 123}`),
			want: map[string]any{"name": "test", "value": float64(123)},
		},
		{
			name: "parses valid JSON with whitespace",
			call: mustToolCall(`  {"name": "test", "value": 123}  `),
			want: map[string]any{"name": "test", "value": float64(123)},
		},
		{
			name: "invalid JSON returns empty object",
			call: mustToolCall(`{"name": "test", value: 123`),
			want: map[string]any{},
		},
		{
			name: "empty arguments returns empty object",
			call: mustToolCall(""),
			want: map[string]any{},
		},
		{
			name: "null arguments returns empty object",
			// TS 里是 arguments: null | undefined；Go 用空字符串表示。
			call: mustToolCall(""),
			want: map[string]any{},
		},
		{
			name: "undefined function returns empty object",
			call: &core.ToolCallDelta{ID: "1"},
			want: map[string]any{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SafeParseToolCallArgs(tc.call)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestGetStringArg(t *testing.T) {
	t.Run("returns string when valid", func(t *testing.T) {
		got, err := GetStringArg(map[string]any{"name": "test"}, "name", false)
		if err != nil || got != "test" {
			t.Fatalf("got %q, %v", got, err)
		}
	})

	errCases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"missing argument", map[string]any{"otherArg": "test"}, "`name` argument is required and must not be empty or whitespace-only. (type string)"},
		{"not a string", map[string]any{"name": 123}, "`name` argument is required and must not be empty or whitespace-only. (type string)"},
		{"empty string", map[string]any{"name": ""}, "Argument name must not be empty or whitespace-only"},
		{"whitespace only", map[string]any{"name": "   "}, "Argument name must not be empty or whitespace-only"},
		{"null args", nil, "`name` argument is required and must not be empty or whitespace-only. (type string)"},
		{"null value", map[string]any{"contents": nil}, "`contents` argument is required and must not be empty or whitespace-only. (type string)"},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			arg := "name"
			if _, ok := tc.args["contents"]; ok {
				arg = "contents"
			}
			_, err := GetStringArg(tc.args, arg, false)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("got err %v, want %q", err, tc.want)
			}
		})
	}

	t.Run("accepts empty when allowEmpty", func(t *testing.T) {
		got, err := GetStringArg(map[string]any{"name": ""}, "name", true)
		if err != nil || got != "" {
			t.Fatalf("got %q, %v", got, err)
		}
		got, err = GetStringArg(map[string]any{"name": "   "}, "name", true)
		if err != nil || got != "   " {
			t.Fatalf("got %q, %v", got, err)
		}
	})

	t.Run("converts parsed JSON object to string", func(t *testing.T) {
		args := map[string]any{"contents": map[string]any{"key": "value", "number": 123}}
		got, err := GetStringArg(args, "contents", false)
		if err != nil {
			t.Fatal(err)
		}
		if got != `{"key":"value","number":123}` {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("converts nested JSON object to string", func(t *testing.T) {
		args := map[string]any{
			"contents": map[string]any{
				"user": map[string]any{
					"name": "John",
					"details": map[string]any{
						"age":         30,
						"preferences": []any{"coding", "reading"},
					},
				},
			},
		}
		got, err := GetStringArg(args, "contents", false)
		if err != nil {
			t.Fatal(err)
		}
		// Go 的 map 会按 key 排序序列化，因此按 JSON 语义比较而非字节顺序。
		var gotJSON, wantJSON any
		if err := json.Unmarshal([]byte(got), &gotJSON); err != nil {
			t.Fatalf("result is not JSON: %v (%q)", err, got)
		}
		want := `{"user":{"name":"John","details":{"age":30,"preferences":["coding","reading"]}}}`
		if err := json.Unmarshal([]byte(want), &wantJSON); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(gotJSON, wantJSON) {
			t.Fatalf("got %s, want %s", got, want)
		}
	})

	t.Run("converts JSON array to string", func(t *testing.T) {
		args := map[string]any{"contents": []any{"item1", "item2", map[string]any{"key": "value"}}}
		got, err := GetStringArg(args, "contents", false)
		if err != nil {
			t.Fatal(err)
		}
		if got != `["item1","item2",{"key":"value"}]` {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("keeps string contents", func(t *testing.T) {
		got, err := GetStringArg(map[string]any{"contents": "already a string"}, "contents", false)
		if err != nil || got != "already a string" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
}

func TestGetOptionalStringArg(t *testing.T) {
	t.Run("undefined when absent", func(t *testing.T) {
		got, ok, err := GetOptionalStringArg(map[string]any{"otherArg": "test"}, "name", false)
		if err != nil || ok || got != "" {
			t.Fatalf("got %q, %v, %v", got, ok, err)
		}
	})
	t.Run("returns string when valid", func(t *testing.T) {
		got, ok, err := GetOptionalStringArg(map[string]any{"name": "test"}, "name", false)
		if err != nil || !ok || got != "test" {
			t.Fatalf("got %q, %v, %v", got, ok, err)
		}
	})
	t.Run("rejects non-string", func(t *testing.T) {
		_, _, err := GetOptionalStringArg(map[string]any{"name": 123}, "name", false)
		if err == nil || err.Error() != "`name` argument is required and must not be empty or whitespace-only. (type string)" {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("rejects empty when not allowed", func(t *testing.T) {
		_, _, err := GetOptionalStringArg(map[string]any{"name": ""}, "name", false)
		if err == nil || err.Error() != "Argument name must not be empty or whitespace-only" {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("accepts empty when allowed", func(t *testing.T) {
		got, ok, err := GetOptionalStringArg(map[string]any{"name": ""}, "name", true)
		if err != nil || !ok || got != "" {
			t.Fatalf("got %q, %v, %v", got, ok, err)
		}
	})
	t.Run("null args are undefined", func(t *testing.T) {
		got, ok, err := GetOptionalStringArg(nil, "name", false)
		if err != nil || ok || got != "" {
			t.Fatalf("got %q, %v, %v", got, ok, err)
		}
	})
}

func TestGetBooleanArg(t *testing.T) {
	t.Run("valid booleans", func(t *testing.T) {
		trueVal, falseVal := true, false
		got, err := GetBooleanArg(map[string]any{"flag": true}, "flag", false)
		if err != nil || got == nil || *got != trueVal {
			t.Fatalf("got %v, %v", got, err)
		}
		got, err = GetBooleanArg(map[string]any{"flag": false}, "flag", false)
		if err != nil || got == nil || *got != falseVal {
			t.Fatalf("got %v, %v", got, err)
		}
	})
	t.Run("undefined when absent and not required", func(t *testing.T) {
		got, err := GetBooleanArg(map[string]any{"otherArg": true}, "flag", false)
		if err != nil || got != nil {
			t.Fatalf("got %v, %v", got, err)
		}
	})
	t.Run("required when missing", func(t *testing.T) {
		_, err := GetBooleanArg(map[string]any{"otherArg": true}, "flag", true)
		if err == nil || err.Error() != "Argument `flag` is required (type boolean)" {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("string true and false", func(t *testing.T) {
		for value, want := range map[string]bool{"true": true, "false": false, "TRUE": true, "FALSE": false} {
			got, err := GetBooleanArg(map[string]any{"flag": value}, "flag", false)
			if err != nil || got == nil || *got != want {
				t.Fatalf("%s: got %v, %v", value, got, err)
			}
		}
	})
	t.Run("rejects other values", func(t *testing.T) {
		for _, value := range []any{1, "yes", map[string]any{}} {
			_, err := GetBooleanArg(map[string]any{"flag": value}, "flag", false)
			if err == nil || err.Error() != "Argument `flag` must be a boolean true or false" {
				t.Fatalf("%v: got %v", value, err)
			}
		}
	})
	t.Run("null args", func(t *testing.T) {
		got, err := GetBooleanArg(nil, "flag", false)
		if err != nil || got != nil {
			t.Fatalf("got %v, %v", got, err)
		}
		_, err = GetBooleanArg(nil, "flag", true)
		if err == nil || err.Error() != "Argument `flag` is required (type boolean)" {
			t.Fatalf("got %v", err)
		}
	})
}

func TestCoerceArgsToSchema(t *testing.T) {
	t.Run("stringifies object when schema expects string", func(t *testing.T) {
		args := map[string]any{"content": map[string]any{"key": "value", "number": 123}}
		schema := map[string]any{"type": "object", "properties": map[string]any{"content": map[string]any{"type": "string"}}}
		got := CoerceArgsToSchema(args, schema)
		if got["content"] != `{"key":"value","number":123}` {
			t.Fatalf("got %v", got["content"])
		}
	})
	t.Run("stringifies array when schema expects string", func(t *testing.T) {
		args := map[string]any{"content": []any{"item1", "item2"}}
		schema := map[string]any{"type": "object", "properties": map[string]any{"content": map[string]any{"type": "string"}}}
		got := CoerceArgsToSchema(args, schema)
		if got["content"] != `["item1","item2"]` {
			t.Fatalf("got %v", got["content"])
		}
	})
	t.Run("leaves string values", func(t *testing.T) {
		args := map[string]any{"content": "hello world"}
		schema := map[string]any{"type": "object", "properties": map[string]any{"content": map[string]any{"type": "string"}}}
		got := CoerceArgsToSchema(args, schema)
		if got["content"] != "hello world" {
			t.Fatalf("got %v", got["content"])
		}
	})
	t.Run("leaves non-string schema types", func(t *testing.T) {
		args := map[string]any{"count": 42, "data": map[string]any{"nested": true}}
		schema := map[string]any{"type": "object", "properties": map[string]any{
			"count": map[string]any{"type": "number"},
			"data":  map[string]any{"type": "object"},
		}}
		got := CoerceArgsToSchema(args, schema)
		if got["count"] != 42 {
			t.Fatalf("got %v", got["count"])
		}
		if !reflect.DeepEqual(got["data"], map[string]any{"nested": true}) {
			t.Fatalf("got %v", got["data"])
		}
	})
	t.Run("unchanged when no schema", func(t *testing.T) {
		args := map[string]any{"content": map[string]any{"key": "value"}}
		got := CoerceArgsToSchema(args, nil)
		if &got == &args || !reflect.DeepEqual(got, args) {
			t.Fatalf("got %v", got)
		}
		// 与 TS 相同：同一对象原样返回（Go 中为同一个 map 引用）。
		if reflect.ValueOf(got).Pointer() != reflect.ValueOf(args).Pointer() {
			t.Fatal("expected the original args map to be returned")
		}
	})
	t.Run("unchanged when schema has no properties", func(t *testing.T) {
		args := map[string]any{"content": map[string]any{"key": "value"}}
		got := CoerceArgsToSchema(args, map[string]any{"type": "object"})
		if reflect.ValueOf(got).Pointer() != reflect.ValueOf(args).Pointer() {
			t.Fatal("expected the original args map to be returned")
		}
	})
	t.Run("mixed args", func(t *testing.T) {
		args := map[string]any{
			"filePath":  "/path/to/file.json",
			"content":   map[string]any{"key": "value"},
			"overwrite": true,
		}
		schema := map[string]any{"type": "object", "properties": map[string]any{
			"filePath":  map[string]any{"type": "string"},
			"content":   map[string]any{"type": "string"},
			"overwrite": map[string]any{"type": "boolean"},
		}}
		got := CoerceArgsToSchema(args, schema)
		if got["filePath"] != "/path/to/file.json" || got["content"] != `{"key":"value"}` || got["overwrite"] != true {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("skips args not in schema", func(t *testing.T) {
		args := map[string]any{"unknown": map[string]any{"key": "value"}, "known": "hello"}
		schema := map[string]any{"type": "object", "properties": map[string]any{"known": map[string]any{"type": "string"}}}
		got := CoerceArgsToSchema(args, schema)
		if !reflect.DeepEqual(got["unknown"], map[string]any{"key": "value"}) || got["known"] != "hello" {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("does not coerce numbers or booleans", func(t *testing.T) {
		args := map[string]any{"content": 42, "flag": true}
		schema := map[string]any{"type": "object", "properties": map[string]any{
			"content": map[string]any{"type": "string"},
			"flag":    map[string]any{"type": "string"},
		}}
		got := CoerceArgsToSchema(args, schema)
		if got["content"] != 42 || got["flag"] != true {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("does not mutate the original args", func(t *testing.T) {
		args := map[string]any{"content": map[string]any{"key": "value"}}
		schema := map[string]any{"type": "object", "properties": map[string]any{"content": map[string]any{"type": "string"}}}
		CoerceArgsToSchema(args, schema)
		if !reflect.DeepEqual(args["content"], map[string]any{"key": "value"}) {
			t.Fatalf("args mutated: %v", args["content"])
		}
	})
}

func TestGetNumberArg(t *testing.T) {
	cases := []struct {
		name    string
		args    map[string]any
		want    int64
		wantErr string
	}{
		{"valid number", map[string]any{"count": 42}, 42, ""},
		{"string number", map[string]any{"count": "42"}, 42, ""},
		{"floors decimals", map[string]any{"count": 42.7}, 42, ""},
		{"parses and floors string decimal", map[string]any{"count": "42.7"}, 42, ""},
		{"missing", map[string]any{"otherArg": 42}, 0, "Argument `count` is required (type number)"},
		{"not a number string", map[string]any{"count": "not-a-number"}, 0, "Argument `count` must be a valid number"},
		{"boolean", map[string]any{"count": true}, 0, "Argument `count` must be a valid number"},
		{"object", map[string]any{"count": map[string]any{}}, 0, "Argument `count` must be a valid number"},
		{"negative number", map[string]any{"count": -5}, -5, ""},
		{"negative string", map[string]any{"count": "-10"}, -10, ""},
		{"zero", map[string]any{"count": 0}, 0, ""},
		{"null args", nil, 0, "Argument `count` is required (type number)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := GetNumberArg(tc.args, "count")
			if tc.wantErr != "" {
				if err == nil || err.Error() != tc.wantErr {
					t.Fatalf("got err %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}
