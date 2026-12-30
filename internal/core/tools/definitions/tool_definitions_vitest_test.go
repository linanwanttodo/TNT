// 工具定义结构自检：每个导出工具都有 function 与 parameters，
// 且 required 中每个参数都在 properties 中声明了 type。
// 来源：core/tools/definitions/toolDefinitions.vitest.ts
package definitions

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

type definitionsTestIDE struct {
	core.IDE
}

func (f *definitionsTestIDE) GetWorkspaceDirs(context.Context) ([]string, error) {
	return []string{}, nil
}
func (f *definitionsTestIDE) FileExists(context.Context, string) (bool, error) { return false, nil }

func requiredParams(t *testing.T, parameters map[string]any) []string {
	t.Helper()
	raw, exists := parameters["required"]
	if !exists || raw == nil {
		return nil
	}
	switch typed := raw.(type) {
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			s, ok := item.(string)
			if !ok {
				t.Fatalf("required parameter is not a string: %#v", item)
			}
			out = append(out, s)
		}
		return out
	case []string:
		return typed
	default:
		t.Fatalf("parameters.required is not an array: %#v", raw)
		return nil
	}
}

func TestToolDefinitions(t *testing.T) {
	mockParams := core.ConfigDependentToolParams{
		Rules:                   []core.RuleWithSource{},
		EnableExperimentalTools: false,
		IsRemote:                false,
		ModelName:               "a model",
		IDE:                     &definitionsTestIDE{},
	}

	toolDefinitions := []any{
		CodebaseTool,
		CreateNewFileTool,
		CreateRuleBlock,
		EditFileTool,
		FetchUrlContentTool,
		GlobSearchTool,
		GrepSearchTool,
		LSTool,
		MultiEditTool,
		ReadCurrentlyOpenFileTool,
		ReadFileTool,
		ReadFileRangeTool,
		ReadSkillTool,
		RequestRuleTool,
		RunTerminalCommandTool,
		SingleFindAndReplaceTool,
		ViewDiffTool,
		ViewRepoMapTool,
		ViewSubdirectoryTool,
	}

	for index, definition := range toolDefinitions {
		var tool core.Tool
		switch typed := definition.(type) {
		case core.Tool:
			tool = typed
		case core.GetTool:
			built, err := typed(mockParams)
			if err != nil {
				t.Fatalf("tool %d GetTool failed: %v", index, err)
			}
			tool = built
		default:
			t.Fatalf("tool %d has unexpected type %T", index, definition)
		}

		if tool.Type != "function" {
			t.Fatalf("tool %d (%s) type = %q, want function", index, tool.Function.Name, tool.Type)
		}
		if tool.Function.Name == "" {
			t.Fatalf("tool %d has empty function name", index)
		}
		parameters := tool.Function.Parameters
		if parameters == nil {
			t.Fatalf("tool %s has no parameters", tool.Function.Name)
		}

		required := requiredParams(t, parameters)
		if len(required) == 0 {
			continue
		}
		properties, ok := parameters["properties"].(map[string]any)
		if !ok || properties == nil {
			t.Fatalf("tool %s parameters missing properties", tool.Function.Name)
		}
		for _, param := range required {
			property, exists := properties[param]
			if !exists {
				t.Fatalf("tool %s missing required property %q", tool.Function.Name, param)
			}
			propertyMap, ok := property.(map[string]any)
			if !ok {
				t.Fatalf("tool %s property %q is not an object", tool.Function.Name, param)
			}
			propertyType, ok := propertyMap["type"].(string)
			if !ok || propertyType == "" {
				t.Fatalf("tool %s property %q missing string type", tool.Function.Name, param)
			}
		}
	}
}
