// chat-completion 工具覆盖测试：描述覆盖、禁用过滤、未知名字忽略且不修改原列表。
//
// 来源：extensions/cli/src/tools/applyToolOverrides.test.ts
package tools

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	coretools "github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

func overrideStrPtr(value string) *string { return &value }
func overrideBoolPtr(value bool) *bool    { return &value }

func mockChatTools() []core.Tool {
	return []core.Tool{
		{Type: "function", Function: core.ToolFunction{Name: "read_file", Description: "Read a file"}},
		{Type: "function", Function: core.ToolFunction{Name: "write_file", Description: "Write a file"}},
	}
}

func TestApplyChatCompletionToolOverrides(t *testing.T) {
	t.Run("returns tools unchanged when no overrides", func(t *testing.T) {
		mockTools := mockChatTools()
		if result := coretools.ApplyChatCompletionToolOverrides(mockTools, nil); !reflect.DeepEqual(result, mockTools) {
			t.Fatalf("result = %+v", result)
		}
		if result := coretools.ApplyChatCompletionToolOverrides(mockTools, map[string]schemas.ToolOverrideConfig{}); !reflect.DeepEqual(result, mockTools) {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("applies description override", func(t *testing.T) {
		result := coretools.ApplyChatCompletionToolOverrides(mockChatTools(), map[string]schemas.ToolOverrideConfig{
			"read_file": {Description: overrideStrPtr("Custom read description")},
		})
		if result[0].Function.Description != "Custom read description" {
			t.Fatalf("read description = %q", result[0].Function.Description)
		}
		if result[1].Function.Description != "Write a file" {
			t.Fatalf("write description = %q", result[1].Function.Description)
		}
	})

	t.Run("filters out disabled tools", func(t *testing.T) {
		result := coretools.ApplyChatCompletionToolOverrides(mockChatTools(), map[string]schemas.ToolOverrideConfig{
			"read_file": {Disabled: overrideBoolPtr(true)},
		})
		if len(result) != 1 || result[0].Function.Name != "write_file" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("handles multiple overrides", func(t *testing.T) {
		result := coretools.ApplyChatCompletionToolOverrides(mockChatTools(), map[string]schemas.ToolOverrideConfig{
			"read_file":  {Description: overrideStrPtr("Custom read")},
			"write_file": {Description: overrideStrPtr("Custom write")},
		})
		if result[0].Function.Description != "Custom read" || result[1].Function.Description != "Custom write" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("ignores overrides for non-existent tools", func(t *testing.T) {
		mockTools := mockChatTools()
		result := coretools.ApplyChatCompletionToolOverrides(mockTools, map[string]schemas.ToolOverrideConfig{
			"non_existent_tool": {Description: overrideStrPtr("Should be ignored")},
		})
		if !reflect.DeepEqual(result, mockTools) {
			t.Fatalf("result = %+v, want unchanged", result)
		}
	})

	t.Run("does not mutate original tools", func(t *testing.T) {
		mockTools := mockChatTools()
		originalDescription := mockTools[0].Function.Description
		coretools.ApplyChatCompletionToolOverrides(mockTools, map[string]schemas.ToolOverrideConfig{
			"read_file": {Description: overrideStrPtr("Modified description")},
		})
		if mockTools[0].Function.Description != originalDescription {
			t.Fatalf("original description = %q, want %q", mockTools[0].Function.Description, originalDescription)
		}
	})
}
