// 文件用途：工具层通用工具：显示名查找与 <tool> 文本调用解析。
//
// 来源：extensions/cli/src/tools/index.test.ts
package tools_test

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

// t247FindTool 按名字在全部内置工具里取工具定义。
func t247FindTool(t *testing.T, name string) *tools.Tool {
	t.Helper()
	for _, tool := range tools.AllBuiltInTools() {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("tool %q not found in AllBuiltInTools", name)
	return nil
}

func TestT247GetToolDisplayName(t *testing.T) {
	t.Run("should return display name for known tool", func(t *testing.T) {
		if got := tools.GetToolDisplayName("Read"); got != "Read" {
			t.Fatalf("got %q, want %q", got, "Read")
		}
	})

	t.Run("should return original name for unknown tool", func(t *testing.T) {
		if got := tools.GetToolDisplayName("unknown_tool"); got != "unknown_tool" {
			t.Fatalf("got %q, want %q", got, "unknown_tool")
		}
	})

	t.Run("should handle empty string", func(t *testing.T) {
		if got := tools.GetToolDisplayName(""); got != "" {
			t.Fatalf("got %q, want %q", got, "")
		}
	})
}

func TestT247ExtractToolCalls(t *testing.T) {
	toValues := func(calls []tools.ToolCallExtract) []map[string]any {
		out := make([]map[string]any, 0, len(calls))
		for _, call := range calls {
			out = append(out, map[string]any{"name": call.Name, "arguments": call.Arguments})
		}
		return out
	}
	expectCalls := func(t *testing.T, response string, want []map[string]any) {
		t.Helper()
		got := toValues(tools.ExtractToolCalls(response))
		if len(got) == 0 && len(want) == 0 {
			return
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	}

	t.Run("should extract single tool call", func(t *testing.T) {
		response := `Here's the result:
<tool>{"name": "Read", "arguments": {"filepath": "/path/to/file.txt"}}</tool>
Done.`
		expectCalls(t, response, []map[string]any{
			{"name": "Read", "arguments": map[string]any{"filepath": "/path/to/file.txt"}},
		})
	})

	t.Run("should extract multiple tool calls", func(t *testing.T) {
		response := `First call:
<tool>{"name": "Read", "arguments": {"filepath": "/file1.txt"}}</tool>
Second call:
<tool>{"name": "Write", "arguments": {"filepath": "/file2.txt", "content": "hello"}}</tool>
Done.`
		expectCalls(t, response, []map[string]any{
			{"name": "Read", "arguments": map[string]any{"filepath": "/file1.txt"}},
			{"name": "Write", "arguments": map[string]any{"filepath": "/file2.txt", "content": "hello"}},
		})
	})

	t.Run("should handle tool calls with complex arguments", func(t *testing.T) {
		response := `<tool>{"name": "Search", "arguments": {"pattern": "function.*test", "path": "/src", "options": {"recursive": true, "ignoreCase": false}}}</tool>`
		expectCalls(t, response, []map[string]any{
			{"name": "Search", "arguments": map[string]any{
				"pattern": "function.*test",
				"path":    "/src",
				"options": map[string]any{"recursive": true, "ignoreCase": false},
			}},
		})
	})

	t.Run("should handle multiline tool calls", func(t *testing.T) {
		response := `<tool>{
  "name": "Write",
  "arguments": {
    "filepath": "/path/to/file.txt",
    "content": "Line 1\nLine 2\nLine 3"
  }
}</tool>`
		expectCalls(t, response, []map[string]any{
			{"name": "Write", "arguments": map[string]any{
				"filepath": "/path/to/file.txt",
				"content":  "Line 1\nLine 2\nLine 3",
			}},
		})
	})

	t.Run("should return empty array when no tool calls found", func(t *testing.T) {
		expectCalls(t, `This is just regular text with no tool calls.`, nil)
	})

	t.Run("should handle empty response", func(t *testing.T) {
		expectCalls(t, "", nil)
	})

	t.Run("should ignore malformed tool calls", func(t *testing.T) {
		response := `Good call:
<tool>{"name": "Read", "arguments": {"filepath": "/file.txt"}}</tool>
Bad call:
<tool>{"name": "invalid_json", "arguments": {malformed json}}</tool>
Another good call:
<tool>{"name": "Write", "arguments": {"filepath": "/file2.txt", "content": "test"}}</tool>`
		expectCalls(t, response, []map[string]any{
			{"name": "Read", "arguments": map[string]any{"filepath": "/file.txt"}},
			{"name": "Write", "arguments": map[string]any{"filepath": "/file2.txt", "content": "test"}},
		})
	})

	t.Run("should ignore tool calls missing required fields", func(t *testing.T) {
		response := `Missing name:
<tool>{"arguments": {"filepath": "/file.txt"}}</tool>
Missing arguments:
<tool>{"name": "Read"}</tool>
Valid call:
<tool>{"name": "Read", "arguments": {"filepath": "/file.txt"}}</tool>`
		expectCalls(t, response, []map[string]any{
			{"name": "Read", "arguments": map[string]any{"filepath": "/file.txt"}},
		})
	})

	t.Run("should handle tool calls with empty arguments", func(t *testing.T) {
		response := `<tool>{"name": "List", "arguments": {}}</tool>`
		expectCalls(t, response, []map[string]any{
			{"name": "List", "arguments": map[string]any{}},
		})
	})

	t.Run("should handle tool calls with null arguments", func(t *testing.T) {
		response := `<tool>{"name": "exit", "arguments": null}</tool>`
		expectCalls(t, response, nil)
	})

	t.Run("should handle nested tool tags", func(t *testing.T) {
		response := `<tool>{"name": "Write", "arguments": {"filepath": "/file.txt", "content": "Some content with <tool> tags inside"}}</tool>`
		expectCalls(t, response, []map[string]any{
			{"name": "Write", "arguments": map[string]any{
				"filepath": "/file.txt",
				"content":  "Some content with <tool> tags inside",
			}},
		})
	})
}
