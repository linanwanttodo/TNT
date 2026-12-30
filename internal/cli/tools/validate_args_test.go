// 参数校验：缺必填项、错别名、类型错、数组子项、枚举、嵌套对象与整体形状描述。
// 来源：extensions/cli/src/tools/validateArgs.test.ts
package tools_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func validateCall(t *testing.T, tool tools.Tool, args any) error {
	t.Helper()
	return tools.ValidateToolCallArgs(tools.ToolCall{
		ID:           "call_1",
		Name:         tool.Name,
		Arguments:    args,
		ArgumentsStr: "{}",
	}, tool)
}

func TestValidateToolCallArgs(t *testing.T) {
	read := findBuiltInTool(t, "Read")
	multiEdit := findBuiltInTool(t, "MultiEdit")

	t.Run("lets a well-formed call through", func(t *testing.T) {
		if err := validateCall(t, *read, map[string]any{"filepath": "src/a.ts"}); err != nil {
			t.Fatal(err)
		}
		if err := validateCall(t, *read, map[string]any{"filepath": "src/a.ts", "start_line": float64(10), "end_line": float64(20)}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("names a missing required argument and shows the shape instead", func(t *testing.T) {
		err := validateCall(t, *read, map[string]any{})
		if err == nil {
			t.Fatal("expected validation error")
		}
		message := err.Error()
		if !strings.Contains(message, "filepath") || !strings.Contains(message, "required by this tool and not sent") {
			t.Fatalf("unexpected message: %s", message)
		}
		var tntErr *util.TntError
		if !errors.As(err, &tntErr) {
			t.Fatalf("expected TntError, got %T", err)
		}
		// Go 端按参数名排序描述形状；内容与 TS 相同。
		expected := `Expected: {"end_line"?: number, "filepath": string, "limit"?: number, "offset"?: number, "pages"?: string, "start_line"?: number}`
		if !strings.Contains(message, expected) {
			t.Fatalf("missing expected shape %s in:\n%s", expected, message)
		}
	})

	t.Run("points at the argument that was sent under another name", func(t *testing.T) {
		err := validateCall(t, *read, map[string]any{"path": "src/a.ts"})
		if err == nil {
			t.Fatal("expected validation error")
		}
		message := err.Error()
		if !strings.Contains(message, `a value arrived as "path"`) || !strings.Contains(message, `this tool names it "filepath"`) {
			t.Fatalf("unexpected message: %s", message)
		}
	})

	t.Run("rejects a value of the wrong type and quotes what arrived", func(t *testing.T) {
		issues := tools.FindArgIssues(read.Parameters, map[string]any{
			"filepath":   "src/a.ts",
			"start_line": "10",
		})
		if len(issues) != 1 {
			t.Fatalf("issues = %v", issues)
		}
		if !strings.Contains(issues[0], `"start_line": expected a number, got string`) || !strings.Contains(issues[0], `"10"`) {
			t.Fatalf("unexpected issue: %s", issues[0])
		}
	})

	t.Run("goes into an array's items, which the old check could not see", func(t *testing.T) {
		issues := tools.FindArgIssues(multiEdit.Parameters, map[string]any{
			"file_path": "src/a.ts",
			"edits": []any{
				map[string]any{"old_string": "a", "new_string": "b"},
				map[string]any{"old_string": float64(5)},
			},
		})
		joined := strings.Join(issues, "\n")
		if !strings.Contains(joined, `"edits[1].old_string": expected a string, got integer (5)`) {
			t.Fatalf("unexpected issues: %v", issues)
		}
		if !strings.Contains(joined, `"edits[1].new_string"`) {
			t.Fatalf("unexpected issues: %v", issues)
		}
		if len(issues) != 2 {
			t.Fatalf("issues = %v", issues)
		}
	})

	t.Run("rejects an array sent as an object and an object sent as a string", func(t *testing.T) {
		arrayIssues := tools.FindArgIssues(multiEdit.Parameters, map[string]any{
			"file_path": "a",
			"edits":     map[string]any{"old_string": "a", "new_string": "b"},
		})
		if !strings.Contains(arrayIssues[0], `"edits": expected an array, got object`) {
			t.Fatalf("unexpected issue: %s", arrayIssues[0])
		}
		objectIssues := tools.FindArgIssues(read.Parameters, "src/a.ts")
		if !strings.Contains(objectIssues[0], "arguments must be a single JSON object, got string") {
			t.Fatalf("unexpected issue: %s", objectIssues[0])
		}
	})

	t.Run("checks an enum against the options the tool declared", func(t *testing.T) {
		demo := tools.Tool{Name: "Demo", Parameters: tools.ToolParametersSchema{
			Type:     "object",
			Required: []string{"mode"},
			Properties: map[string]tools.ParameterSchema{
				"mode": {Type: "string", Description: "", Enum: []string{"add", "remove"}},
			},
		}}
		got := tools.FindArgIssues(demo.Parameters, map[string]any{"mode": "drop"})
		if len(got) != 1 || got[0] != `"mode": "drop" is not one of "add", "remove"` {
			t.Fatalf("issues = %v", got)
		}
		if len(tools.FindArgIssues(demo.Parameters, map[string]any{"mode": "add"})) != 0 {
			t.Fatal("valid enum should pass")
		}
	})

	t.Run("reaches into a nested object, but refuses to guess about a schema it does not know", func(t *testing.T) {
		demo := tools.Tool{Name: "Demo", Parameters: tools.ToolParametersSchema{
			Type:     "object",
			Required: []string{"filter"},
			Properties: map[string]tools.ParameterSchema{
				"filter": {
					Type:        "object",
					Description: "",
					Required:    []string{"path"},
					Properties: map[string]tools.ParameterSchema{
						"path": {Type: "string", Description: ""},
						"deep": {Type: "boolean", Description: ""},
					},
				},
				"flexible": {Type: "", Description: ""},
			},
		}}
		got := tools.FindArgIssues(demo.Parameters, map[string]any{
			"filter":   map[string]any{"deep": "yes"},
			"flexible": map[string]any{"anyOf": []any{1, 2}},
		})
		want := []string{
			`"filter.path": required by this tool and not sent`,
			`"filter.deep": expected a boolean, got string ("yes")`,
		}
		if len(got) != len(want) {
			t.Fatalf("issues = %v", got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("issue[%d] = %q, want %q", i, got[i], want[i])
			}
		}
	})

	t.Run("describes the whole shape, optional fields marked, arrays shown as items", func(t *testing.T) {
		if got := tools.DescribeExpectedArgs(multiEdit.Parameters); !strings.Contains(got, `"edits": [{"new_string": string, "old_string": string`) {
			t.Fatalf("shape = %s", got)
		}
		if got := tools.DescribeExpectedArgs(read.Parameters); !strings.Contains(got, `"start_line"?: number`) {
			t.Fatalf("shape = %s", got)
		}
	})

	t.Run("reports every problem at once, because one field per round is one round per field", func(t *testing.T) {
		issues := tools.FindArgIssues(multiEdit.Parameters, map[string]any{
			"edits": []any{
				map[string]any{"old_string": "a"},
				"not-an-edit",
			},
		})
		if len(issues) != 3 {
			t.Fatalf("issues = %v", issues)
		}
		joined := strings.Join(issues, "\n")
		for _, want := range []string{"file_path", "new_string", "edits[1]: expected an object, got string"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("missing %q in:\n%s", want, joined)
			}
		}
	})
}
