// 文件用途：applyToolOverrides 的覆盖行为测试（逐例对应 TS vitest）。
//
// 来源：core/tools/applyToolOverrides.vitest.ts
package tools

import (
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

func mockToolOverrideTest(name, description string) core.Tool {
	return core.Tool{
		Type:         "function",
		DisplayTitle: name,
		Readonly:     true,
		Group:        "test",
		Function:     core.ToolFunction{Name: name, Description: description},
	}
}

func applyOverridesBoolPtr(v bool) *bool    { return &v }
func applyOverridesStrPtr(v string) *string { return &v }

func TestApplyToolOverrides(t *testing.T) {
	t.Run("should return tools unchanged when no overrides provided", func(t *testing.T) {
		tools := []core.Tool{mockToolOverrideTest("read_file", "Read a file")}
		result := ApplyToolOverrides(tools, nil)
		if !reflect.DeepEqual(result.Tools, tools) {
			t.Fatalf("tools changed: %+v", result.Tools)
		}
		if len(result.Errors) != 0 {
			t.Fatalf("errors = %d", len(result.Errors))
		}
	})

	t.Run("should return tools unchanged when empty overrides array provided", func(t *testing.T) {
		tools := []core.Tool{mockToolOverrideTest("read_file", "Read a file")}
		result := ApplyToolOverrides(tools, []ToolOverride{})
		if !reflect.DeepEqual(result.Tools, tools) {
			t.Fatalf("tools changed: %+v", result.Tools)
		}
		if len(result.Errors) != 0 {
			t.Fatalf("errors = %d", len(result.Errors))
		}
	})

	t.Run("should override description when specified", func(t *testing.T) {
		tools := []core.Tool{mockToolOverrideTest("read_file", "Original description")}
		overrides := []ToolOverride{{Name: "read_file"}}
		overrides[0].Description = applyOverridesStrPtr("New description")
		result := ApplyToolOverrides(tools, overrides)
		if result.Tools[0].Function.Description != "New description" {
			t.Fatalf("description = %q", result.Tools[0].Function.Description)
		}
		if len(result.Errors) != 0 {
			t.Fatalf("errors = %d", len(result.Errors))
		}
	})

	t.Run("should override displayTitle when specified", func(t *testing.T) {
		tools := []core.Tool{mockToolOverrideTest("read_file", "Read a file")}
		overrides := []ToolOverride{{Name: "read_file"}}
		overrides[0].DisplayTitle = applyOverridesStrPtr("Custom Read File")
		result := ApplyToolOverrides(tools, overrides)
		if result.Tools[0].DisplayTitle != "Custom Read File" {
			t.Fatalf("displayTitle = %q", result.Tools[0].DisplayTitle)
		}
	})

	t.Run("should override action phrases when specified", func(t *testing.T) {
		tools := []core.Tool{mockToolOverrideTest("read_file", "Read a file")}
		tools[0].WouldLikeTo = "read {{{ filepath }}}"
		tools[0].IsCurrently = "reading {{{ filepath }}}"
		tools[0].HasAlready = "read {{{ filepath }}}"
		overrides := []ToolOverride{{Name: "read_file"}}
		overrides[0].WouldLikeTo = applyOverridesStrPtr("open {{{ filepath }}}")
		overrides[0].IsCurrently = applyOverridesStrPtr("opening {{{ filepath }}}")
		overrides[0].HasAlready = applyOverridesStrPtr("opened {{{ filepath }}}")
		result := ApplyToolOverrides(tools, overrides)
		if result.Tools[0].WouldLikeTo != "open {{{ filepath }}}" ||
			result.Tools[0].IsCurrently != "opening {{{ filepath }}}" ||
			result.Tools[0].HasAlready != "opened {{{ filepath }}}" {
			t.Fatalf("phrases not overridden: %+v", result.Tools[0])
		}
	})

	t.Run("should disable tools when disabled: true", func(t *testing.T) {
		tools := []core.Tool{
			mockToolOverrideTest("read_file", "Read"),
			mockToolOverrideTest("write_file", "Write"),
		}
		overrides := []ToolOverride{{Name: "read_file"}}
		overrides[0].Disabled = applyOverridesBoolPtr(true)
		result := ApplyToolOverrides(tools, overrides)
		if len(result.Tools) != 1 {
			t.Fatalf("tools = %d", len(result.Tools))
		}
		if result.Tools[0].Function.Name != "write_file" {
			t.Fatalf("name = %q", result.Tools[0].Function.Name)
		}
		if len(result.Errors) != 0 {
			t.Fatalf("errors = %d", len(result.Errors))
		}
	})

	t.Run("should warn when override references unknown tool", func(t *testing.T) {
		tools := []core.Tool{mockToolOverrideTest("read_file", "Read")}
		overrides := []ToolOverride{{Name: "unknown_tool"}}
		overrides[0].Description = applyOverridesStrPtr("test")
		result := ApplyToolOverrides(tools, overrides)
		if len(result.Tools) != 1 {
			t.Fatalf("tools = %d", len(result.Tools))
		}
		if len(result.Errors) != 1 {
			t.Fatalf("errors = %d", len(result.Errors))
		}
		if !strings.Contains(result.Errors[0].Message, "unknown_tool") {
			t.Fatalf("message = %q", result.Errors[0].Message)
		}
		if result.Errors[0].Fatal {
			t.Fatalf("fatal should be false")
		}
	})

	t.Run("should preserve unmodified fields", func(t *testing.T) {
		tools := []core.Tool{mockToolOverrideTest("read_file", "Original")}
		tools[0].Readonly = true
		tools[0].Group = "Built-In"
		overrides := []ToolOverride{{Name: "read_file"}}
		overrides[0].Description = applyOverridesStrPtr("New description")
		result := ApplyToolOverrides(tools, overrides)
		if !result.Tools[0].Readonly || result.Tools[0].Group != "Built-In" || result.Tools[0].DisplayTitle != "read_file" {
			t.Fatalf("fields changed: %+v", result.Tools[0])
		}
	})

	t.Run("should override systemMessageDescription", func(t *testing.T) {
		tools := []core.Tool{mockToolOverrideTest("read_file", "Read")}
		tools[0].SystemMessageDescription = &core.ToolSystemMessageDescription{
			Prefix:      "old prefix",
			ExampleArgs: []any{[]any{"filepath", "/old/path"}},
		}
		overrides := []ToolOverride{{Name: "read_file"}}
		overrides[0].SystemMessageDescription = &schemas.SystemMessageDescriptionOverride{
			Prefix:      applyOverridesStrPtr("new prefix"),
			ExampleArgs: [][]any{{"filepath", "/new/path"}},
		}
		result := ApplyToolOverrides(tools, overrides)
		if result.Tools[0].SystemMessageDescription == nil || result.Tools[0].SystemMessageDescription.Prefix != "new prefix" {
			t.Fatalf("prefix = %+v", result.Tools[0].SystemMessageDescription)
		}
		want := []any{[]any{"filepath", "/new/path"}}
		if !reflect.DeepEqual(result.Tools[0].SystemMessageDescription.ExampleArgs, want) {
			t.Fatalf("exampleArgs = %+v", result.Tools[0].SystemMessageDescription.ExampleArgs)
		}
	})

	t.Run("should partially override systemMessageDescription", func(t *testing.T) {
		tools := []core.Tool{mockToolOverrideTest("read_file", "Read")}
		tools[0].SystemMessageDescription = &core.ToolSystemMessageDescription{
			Prefix:      "old prefix",
			ExampleArgs: []any{[]any{"filepath", "/old/path"}},
		}
		overrides := []ToolOverride{{Name: "read_file"}}
		overrides[0].SystemMessageDescription = &schemas.SystemMessageDescriptionOverride{
			Prefix: applyOverridesStrPtr("new prefix"),
		}
		result := ApplyToolOverrides(tools, overrides)
		if result.Tools[0].SystemMessageDescription == nil || result.Tools[0].SystemMessageDescription.Prefix != "new prefix" {
			t.Fatalf("prefix = %+v", result.Tools[0].SystemMessageDescription)
		}
		want := []any{[]any{"filepath", "/old/path"}}
		if !reflect.DeepEqual(result.Tools[0].SystemMessageDescription.ExampleArgs, want) {
			t.Fatalf("exampleArgs = %+v", result.Tools[0].SystemMessageDescription.ExampleArgs)
		}
	})

	t.Run("should apply multiple overrides", func(t *testing.T) {
		tools := []core.Tool{
			mockToolOverrideTest("read_file", "Read"),
			mockToolOverrideTest("write_file", "Write"),
			mockToolOverrideTest("delete_file", "Delete"),
		}
		overrides := []ToolOverride{
			{Name: "read_file"},
			{Name: "write_file"},
			{Name: "delete_file"},
		}
		overrides[0].Description = applyOverridesStrPtr("Custom read")
		overrides[1].Disabled = applyOverridesBoolPtr(true)
		overrides[2].DisplayTitle = applyOverridesStrPtr("Remove File")
		result := ApplyToolOverrides(tools, overrides)
		if len(result.Tools) != 2 {
			t.Fatalf("tools = %d", len(result.Tools))
		}
		if result.Tools[0].Function.Description != "Custom read" {
			t.Fatalf("description = %q", result.Tools[0].Function.Description)
		}
		if result.Tools[1].DisplayTitle != "Remove File" {
			t.Fatalf("displayTitle = %q", result.Tools[1].DisplayTitle)
		}
		if len(result.Errors) != 0 {
			t.Fatalf("errors = %d", len(result.Errors))
		}
	})

	t.Run("should not mutate original tools array", func(t *testing.T) {
		tools := []core.Tool{mockToolOverrideTest("read_file", "Original")}
		originalDescription := tools[0].Function.Description
		overrides := []ToolOverride{{Name: "read_file"}}
		overrides[0].Description = applyOverridesStrPtr("New description")
		result := ApplyToolOverrides(tools, overrides)
		if tools[0].Function.Description != originalDescription {
			t.Fatalf("original mutated: %q", tools[0].Function.Description)
		}
		if result.Tools[0].Function.Description != "New description" {
			t.Fatalf("result description = %q", result.Tools[0].Function.Description)
		}
	})
}
