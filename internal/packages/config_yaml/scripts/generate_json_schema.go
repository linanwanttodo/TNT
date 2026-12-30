// 脚本：把 config.yaml 的 schema 转成 JSON Schema 文件。
// TS 版依赖 zod-to-json-schema；Go 侧 data.Schema 是 zod 子集，这里直接遍历生成等价 JSON Schema。
//
// 来源：packages/config-yaml/src/scripts/generateJsonSchema.ts
package scripts

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"
)

// fieldToJSONSchema 把 data.Field 递归转成 JSON Schema 对象（$refStrategy: none，即全部内联）。
func fieldToJSONSchema(field data.Field) map[string]any {
	if field.ParseFn != nil {
		// 自定义解析无法静态描述，退化为任意值
		return map[string]any{}
	}
	if len(field.Enum) > 0 {
		enum := make([]any, len(field.Enum))
		for i, v := range field.Enum {
			enum[i] = v
		}
		return map[string]any{"type": "string", "enum": enum}
	}
	switch field.Kind {
	case data.KindString:
		return map[string]any{"type": "string"}
	case data.KindNumber:
		return map[string]any{"type": "number"}
	case data.KindBool:
		return map[string]any{"type": "boolean"}
	case data.KindAny:
		return map[string]any{}
	case data.KindObject:
		return schemaToJSONSchema(field.Fields)
	case data.KindArray:
		items := map[string]any{}
		if field.Elem != nil {
			items = fieldToJSONSchema(*field.Elem)
		}
		return map[string]any{"type": "array", "items": items}
	case data.KindRecord:
		additional := map[string]any{}
		if field.Elem != nil {
			additional = fieldToJSONSchema(*field.Elem)
		}
		return map[string]any{"type": "object", "additionalProperties": additional}
	case data.KindUnion:
		variants := make([]any, 0, len(field.Variants))
		for _, v := range field.Variants {
			variants = append(variants, fieldToJSONSchema(v))
		}
		return map[string]any{"anyOf": variants}
	case data.KindStringOrStringArray:
		return map[string]any{"anyOf": []any{
			map[string]any{"type": "string"},
			map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		}}
	case data.KindStringOrNumber:
		return map[string]any{"anyOf": []any{
			map[string]any{"type": "string"},
			map[string]any{"type": "number"},
		}}
	case data.KindStringNumberBool:
		return map[string]any{"anyOf": []any{
			map[string]any{"type": "string"},
			map[string]any{"type": "number"},
			map[string]any{"type": "boolean"},
		}}
	case data.KindTuple:
		items := make([]any, 0, len(field.Tuple))
		for _, t := range field.Tuple {
			items = append(items, fieldToJSONSchema(t))
		}
		return map[string]any{"type": "array", "items": items}
	default:
		return map[string]any{}
	}
}

func schemaToJSONSchema(schema data.Schema) map[string]any {
	properties := map[string]any{}
	required := []string{}
	for key, field := range schema {
		properties[key] = fieldToJSONSchema(field)
		if !field.Optional {
			required = append(required, key)
		}
	}
	out := map[string]any{
		"type":       "object",
		"properties": properties,
	}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

// ConfigYamlJSONSchema 生成 configYamlSchema 的 JSON Schema（顶层标题 ConfigYaml）。
func ConfigYamlJSONSchema() map[string]any {
	out := schemaToJSONSchema(schemas.ConfigYamlSchema)
	out["$schema"] = "http://json-schema.org/draft-07/schema#"
	out["title"] = "ConfigYaml"
	return out
}

// WriteJSONSchema 把 JSON Schema 写入 outFile（自动创建目录），返回写入路径。
func WriteJSONSchema(outFile string) (string, error) {
	content, err := json.MarshalIndent(ConfigYamlJSONSchema(), "", "  ")
	if err != nil {
		return "", err
	}
	if dir := filepath.Dir(outFile); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}
	finalPath, err := filepath.Abs(outFile)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(finalPath, content, 0o644); err != nil {
		return "", err
	}
	fmt.Printf("JSON schema has been written to %s\n", finalPath)
	return finalPath, nil
}
