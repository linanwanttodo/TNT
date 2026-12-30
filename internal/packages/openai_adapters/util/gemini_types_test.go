// 本文件：gemini_types 的 Schema 转换与消息合并自检。
package util

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func TestConvertOpenAIToolToGeminiFunctionEmptyObjectOmitsParameters(t *testing.T) {
	tool := apis.ChatCompletionTool{
		Type: "function",
		Function: apis.ChatCompletionFunction{
			Name:        "noop",
			Description: "do nothing",
			Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
		},
	}
	fn, err := ConvertOpenAIToolToGeminiFunction(tool)
	if err != nil {
		t.Fatalf("转换失败：%v", err)
	}
	if fn.Parameters != nil {
		t.Fatalf("空 object 参数应省略，得到 %#v", fn.Parameters)
	}
	if fn.Name != "noop" || fn.Description != "do nothing" {
		t.Fatalf("fn = %#v", fn)
	}
}

func TestConvertOpenAIToolToGeminiFunctionRejectsNonFunction(t *testing.T) {
	if _, err := ConvertOpenAIToolToGeminiFunction(apis.ChatCompletionTool{Type: "custom"}); err == nil {
		t.Fatalf("非 function 工具应报错")
	}
	if _, err := ConvertOpenAIToolToGeminiFunction(apis.ChatCompletionTool{
		Type: "function", Function: apis.ChatCompletionFunction{},
	}); err == nil {
		t.Fatalf("缺函数名应报错")
	}
}

func TestConvertJsonSchemaUnionAndNestedProperties(t *testing.T) {
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"kind": map[string]any{
				"anyOf": []any{
					map[string]any{"type": "string"},
					map[string]any{"type": "null"},
				},
				"description": "种类",
			},
			"tags": map[string]any{
				"type":  []any{"array", "null"},
				"items": map[string]any{"type": "string"},
			},
		},
	}
	converted := convertJsonSchemaToGeminiSchema(schema)
	if converted.Type != GeminiSchemaTypeObject {
		t.Fatalf("type = %s", converted.Type)
	}
	kind := converted.Properties["kind"]
	if kind.Type != GeminiSchemaTypeString || !kind.Nullable || kind.Description != "种类" {
		t.Fatalf("union 转换不符：%#v", kind)
	}
	tags := converted.Properties["tags"]
	if tags.Type != GeminiSchemaTypeArray || !tags.Nullable || tags.Items == nil || tags.Items.Type != GeminiSchemaTypeString {
		t.Fatalf("type 数组转换不符：%#v", tags)
	}
	if !reflect.DeepEqual(converted.PropertyOrdering, []string{"kind", "tags"}) {
		t.Fatalf("propertyOrdering = %v", converted.PropertyOrdering)
	}
}

func TestMergeConsecutiveGeminiMessages(t *testing.T) {
	contents := []GeminiChatContent{
		{Role: "user", Parts: []GeminiChatContentPart{{Text: "a"}}},
		{Role: "user", Parts: []GeminiChatContentPart{{Text: "b"}}},
		{Role: "model", Parts: []GeminiChatContentPart{{Text: "c"}}},
	}
	merged := MergeConsecutiveGeminiMessages(contents)
	if len(merged) != 2 {
		t.Fatalf("合并后数量 = %d，期望 2", len(merged))
	}
	if len(merged[0].Parts) != 2 || merged[0].Parts[0].Text != "a" || merged[0].Parts[1].Text != "b" {
		t.Fatalf("合并内容不符：%#v", merged[0].Parts)
	}
	// 原切片不应被修改。
	if len(contents[0].Parts) != 1 {
		t.Fatalf("原切片被就地修改")
	}
}
