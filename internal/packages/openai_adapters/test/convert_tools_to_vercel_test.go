// 本文件：convertToolsToVercelFormat 的行为测试。
// 来源：packages/openai-adapters/src/test/convertToolsToVercel.test.ts
package test

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func TestConvertToolsToVercelFormatNil(t *testing.T) {
	if got := openai_adapters.ConvertToolsToVercelFormat(nil); got != nil {
		t.Fatalf("nil 工具应返回 nil，得到 %#v", got)
	}
}

func TestConvertToolsToVercelFormatEmpty(t *testing.T) {
	if got := openai_adapters.ConvertToolsToVercelFormat([]apis.ChatCompletionTool{}); got != nil {
		t.Fatalf("空工具列表应返回 nil，得到 %#v", got)
	}
}

func TestConvertToolsToVercelFormatSingleFunction(t *testing.T) {
	tools := []apis.ChatCompletionTool{{
		Type: "function",
		Function: apis.ChatCompletionFunction{
			Name:        "readFile",
			Description: "Read a file from disk",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"filepath": map[string]any{"type": "string", "description": "Path to the file"},
				},
				"required": []any{"filepath"},
			},
		},
	}}

	result := openai_adapters.ConvertToolsToVercelFormat(tools)
	if result == nil {
		t.Fatalf("结果不应为 nil")
	}
	tool, ok := result["readFile"]
	if !ok {
		t.Fatalf("缺少 readFile 工具")
	}
	if tool.Description != "Read a file from disk" {
		t.Fatalf("description = %q", tool.Description)
	}
	if tool.InputSchema == nil {
		t.Fatalf("inputSchema 不应为 nil")
	}
	if tool.InputSchema["type"] != "object" || tool.InputSchema["additionalProperties"] != false {
		t.Fatalf("inputSchema 未做 strict 处理：%#v", tool.InputSchema)
	}
}

func TestConvertToolsToVercelFormatMultiple(t *testing.T) {
	tools := []apis.ChatCompletionTool{
		{
			Type: "function",
			Function: apis.ChatCompletionFunction{
				Name:        "readFile",
				Description: "Read a file",
				Parameters: map[string]any{
					"type":       "object",
					"properties": map[string]any{"filepath": map[string]any{"type": "string"}},
				},
			},
		},
		{
			Type: "function",
			Function: apis.ChatCompletionFunction{
				Name:        "writeFile",
				Description: "Write a file",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"filepath": map[string]any{"type": "string"},
						"content":  map[string]any{"type": "string"},
					},
				},
			},
		},
	}

	result := openai_adapters.ConvertToolsToVercelFormat(tools)
	if len(result) != 2 {
		t.Fatalf("工具数量 = %d，期望 2", len(result))
	}
	if result["readFile"].Description != "Read a file" || result["writeFile"].Description != "Write a file" {
		t.Fatalf("description 不符：%#v", result)
	}
}

func TestConvertToolsToVercelFormatWithoutDescription(t *testing.T) {
	tools := []apis.ChatCompletionTool{{
		Type: "function",
		Function: apis.ChatCompletionFunction{
			Name:       "testTool",
			Parameters: map[string]any{"type": "object", "properties": map[string]any{}},
		},
	}}
	result := openai_adapters.ConvertToolsToVercelFormat(tools)
	if _, ok := result["testTool"]; !ok {
		t.Fatalf("缺少 testTool")
	}
	if result["testTool"].Description != "" {
		t.Fatalf("description 应为空，得到 %q", result["testTool"].Description)
	}
}

func TestConvertToolsToVercelFormatFiltersNonFunction(t *testing.T) {
	tools := []apis.ChatCompletionTool{
		{
			Type: "function",
			Function: apis.ChatCompletionFunction{
				Name:        "validTool",
				Description: "Valid tool",
				Parameters:  map[string]any{"type": "object"},
			},
		},
		{Type: "custom"},
	}
	result := openai_adapters.ConvertToolsToVercelFormat(tools)
	if len(result) != 1 {
		t.Fatalf("工具数量 = %d，期望 1", len(result))
	}
	if _, ok := result["validTool"]; !ok {
		t.Fatalf("缺少 validTool")
	}
}

func TestConvertToolsToVercelFormatAllFiltered(t *testing.T) {
	tools := []apis.ChatCompletionTool{{Type: "custom"}}
	if got := openai_adapters.ConvertToolsToVercelFormat(tools); got != nil {
		t.Fatalf("全部被过滤应返回 nil，得到 %#v", got)
	}
}

func TestConvertToolsToVercelFormatPreservesSchemaStructure(t *testing.T) {
	tools := []apis.ChatCompletionTool{{
		Type: "function",
		Function: apis.ChatCompletionFunction{
			Name:        "complexTool",
			Description: "A complex tool",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "Name parameter"},
					"age":  map[string]any{"type": "number", "minimum": float64(0), "maximum": float64(120)},
					"tags": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
				"required": []any{"name"},
			},
		},
	}}
	result := openai_adapters.ConvertToolsToVercelFormat(tools)
	schema := result["complexTool"].InputSchema
	if schema == nil {
		t.Fatalf("inputSchema 不应为 nil")
	}
	properties, _ := schema["properties"].(map[string]any)
	if len(properties) != 3 {
		t.Fatalf("properties 数量 = %d，期望 3", len(properties))
	}
	required, _ := schema["required"].([]string)
	requiredSet := map[string]bool{}
	for _, key := range required {
		requiredSet[key] = true
	}
	for _, key := range []string{"name", "age", "tags"} {
		if !requiredSet[key] {
			t.Fatalf("required 缺少 %s：%#v", key, required)
		}
	}
	age, _ := properties["age"].(map[string]any)
	if age["minimum"] != float64(0) || age["maximum"] != float64(120) {
		t.Fatalf("age schema 数值约束丢失：%#v", age)
	}
}
