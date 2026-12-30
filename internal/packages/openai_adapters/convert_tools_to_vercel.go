// 本文件：把 OpenAI 函数工具转成 Vercel AI SDK 工具表，并把 JSON Schema
// 处理成 OpenAI strict 模式兼容（对象补 additionalProperties:false 与 required 全量）。
// 来源：packages/openai-adapters/src/convertToolsToVercel.ts
package openai_adapters

import (
	"encoding/json"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// VercelTool 是 Vercel AI SDK 的工具定义（Go 侧 inputSchema 直接放处理后的 JSON Schema）。
type VercelTool struct {
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"inputSchema"`
}

// asSchemaMap 把 any 形状的 JSON Schema 归一成 map；非对象返回 nil。
func asSchemaMap(value any) map[string]any {
	if m, ok := value.(map[string]any); ok {
		return m
	}
	if value == nil {
		return nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	return m
}

// makeOpenAIStrictCompatible 递归改造 schema：所有 object 补
// additionalProperties:false 并把 properties 全部列入 required。
func makeOpenAIStrictCompatible(schema map[string]any) map[string]any {
	if schema == nil {
		return nil
	}
	result := make(map[string]any, len(schema))
	for k, v := range schema {
		result[k] = v
	}

	if result["type"] == "object" {
		result["additionalProperties"] = false
		if properties := asSchemaMap(result["properties"]); properties != nil {
			keys := make([]string, 0, len(properties))
			nextProperties := make(map[string]any, len(properties))
			for key, value := range properties {
				keys = append(keys, key)
				nextProperties[key] = makeOpenAIStrictCompatible(asSchemaMap(value))
			}
			result["required"] = keys
			result["properties"] = nextProperties
		}
	}

	if items, ok := result["items"]; ok && items != nil {
		result["items"] = makeOpenAIStrictCompatible(asSchemaMap(items))
	}
	for _, key := range []string{"anyOf", "oneOf", "allOf"} {
		if list, ok := result[key].([]any); ok {
			next := make([]any, len(list))
			for i, entry := range list {
				next[i] = makeOpenAIStrictCompatible(asSchemaMap(entry))
			}
			result[key] = next
		} else if list, ok := result[key].([]map[string]any); ok {
			next := make([]any, len(list))
			for i, entry := range list {
				next[i] = makeOpenAIStrictCompatible(entry)
			}
			result[key] = next
		}
	}

	return result
}

// ensureValidFunctionSchema 保证顶层 schema 是 type:object 且带 properties。
func ensureValidFunctionSchema(schema map[string]any) map[string]any {
	if schema == nil {
		return map[string]any{"type": "object", "properties": map[string]any{}}
	}
	result := make(map[string]any, len(schema)+2)
	for k, v := range schema {
		result[k] = v
	}
	if result["type"] != "object" {
		result["type"] = "object"
	}
	if properties := asSchemaMap(result["properties"]); properties == nil {
		result["properties"] = map[string]any{}
	}
	return result
}

// ConvertToolsToVercelFormat 把 OpenAI 工具数组转成以工具名为键的 Vercel 工具表；
// 空输入或全部非 function 工具时返回 nil。
func ConvertToolsToVercelFormat(openaiTools []apis.ChatCompletionTool) map[string]VercelTool {
	if len(openaiTools) == 0 {
		return nil
	}
	vercelTools := make(map[string]VercelTool)
	for _, tool := range openaiTools {
		if tool.Type != "function" {
			continue
		}
		validSchema := ensureValidFunctionSchema(asSchemaMap(tool.Function.Parameters))
		processedSchema := makeOpenAIStrictCompatible(validSchema)
		vercelTools[tool.Function.Name] = VercelTool{
			Description: tool.Function.Description,
			InputSchema: processedSchema,
		}
	}
	if len(vercelTools) == 0 {
		return nil
	}
	return vercelTools
}
