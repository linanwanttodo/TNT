// 子代理结构化输出契约：子 agent 的报告按调用方给的 JSON schema 校验，
// 父侧拿到可程序化判断的结果。strict 下不合 schema 算失败，permissive 下
// 只告警并保留原文。schema 只认常用子集，未知关键字忽略。
//
// 来源：core/subagent/outputSchema.ts
package subagent

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strings"
)

// SchemaMode 是结构化输出契约的严格度。
type SchemaMode string

const (
	SchemaModeStrict     SchemaMode = "strict"
	SchemaModePermissive SchemaMode = "permissive"
)

// EffectiveSchemaMode 规范化模式：空值按 strict 处理。
func EffectiveSchemaMode(mode SchemaMode) SchemaMode {
	if strings.EqualFold(strings.TrimSpace(string(mode)), string(SchemaModePermissive)) {
		return SchemaModePermissive
	}
	return SchemaModeStrict
}

// StructuredOutput 是按 schema 校验后的子 agent 结果。
type StructuredOutput struct {
	// Value 是从报告里解析出的 JSON 值；解析失败时为 nil。
	Value any
	// Valid 表示解析成功且通过 schema 校验。
	Valid bool
	// Error 是不合规的原因；strict 下当作失败，permissive 下当作告警。
	Error string
	// Raw 是未经改写的原始报告，permissive 失败时保留给父侧。
	Raw  string
	Mode SchemaMode
}

// StrictFailure 表示 strict 模式下契约失败，调用方应把它当作委派失败。
func (o StructuredOutput) StrictFailure() bool {
	return !o.Valid && EffectiveSchemaMode(o.Mode) == SchemaModeStrict
}

// StructuredVerdict 从结构化结果里读 verdict 字段，作为文本 VERDICT 行的替代。
func StructuredVerdict(output StructuredOutput) (SubAgentVerdict, bool) {
	object, ok := output.Value.(map[string]any)
	if !ok {
		return "", false
	}
	raw, _ := object["verdict"].(string)
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "pass":
		return VerdictPass, true
	case "fail":
		return VerdictFail, true
	case "partial":
		return VerdictPartial, true
	}
	return "", false
}

var fencedJSON = regexp.MustCompile("(?s)```(?:json)?\\s*(.*?)```")

// ParseStructuredOutput 从报告里取出 JSON 并按 schema 校验。
// 没给 schema（空或 null）时只要求报告里存在 JSON 值。
func ParseStructuredOutput(report string, schema json.RawMessage, mode SchemaMode) StructuredOutput {
	mode = EffectiveSchemaMode(mode)
	output := StructuredOutput{Raw: report, Mode: mode}
	trimmedSchema := strings.TrimSpace(string(schema))
	var schemaValue any
	if trimmedSchema != "" && trimmedSchema != "null" {
		if err := json.Unmarshal([]byte(trimmedSchema), &schemaValue); err != nil {
			output.Error = "invalid output schema: " + err.Error()
			return output
		}
	}
	value, ok := extractJSONValue(report)
	if !ok {
		output.Error = "no JSON value found in report"
		return output
	}
	output.Value = value
	if schemaValue == nil {
		output.Valid = true
		return output
	}
	schemaMap, ok := schemaValue.(map[string]any)
	if !ok {
		output.Error = "output schema must be a JSON object"
		return output
	}
	if problems := validateSchemaValue(value, schemaMap, "$"); len(problems) > 0 {
		output.Error = strings.Join(problems, "; ")
		return output
	}
	output.Valid = true
	return output
}

// extractJSONValue 从报告里找最后一个顶层 JSON 对象或数组：先试整段文本，
// 再试围栏代码块，最后按配平括号扫描，取结束位置最靠后的合法值。
func extractJSONValue(report string) (any, bool) {
	trimmed := strings.TrimSpace(report)
	if trimmed == "" {
		return nil, false
	}
	var value any
	if err := json.Unmarshal([]byte(trimmed), &value); err == nil {
		if _, ok := value.(map[string]any); ok {
			return value, true
		}
		if _, ok := value.([]any); ok {
			return value, true
		}
	}
	for _, match := range fencedJSON.FindAllStringSubmatch(report, -1) {
		if len(match) < 2 {
			continue
		}
		var fenced any
		if err := json.Unmarshal([]byte(strings.TrimSpace(match[1])), &fenced); err == nil {
			if _, ok := fenced.(map[string]any); ok {
				return fenced, true
			}
			if _, ok := fenced.([]any); ok {
				return fenced, true
			}
		}
	}
	var best any
	bestEnd := -1
	for start := 0; start < len(report); start++ {
		if report[start] != '{' && report[start] != '[' {
			continue
		}
		end := balancedJSONEnd(report, start)
		if end <= start {
			continue
		}
		var candidate any
		if err := json.Unmarshal([]byte(report[start:end]), &candidate); err != nil {
			continue
		}
		if end > bestEnd {
			best, bestEnd = candidate, end
		}
	}
	if bestEnd < 0 {
		return nil, false
	}
	return best, true
}

// balancedJSONEnd 从 start 处的 { 或 [ 出发，返回配平括号后的结束下标；不成立时返回 0。
func balancedJSONEnd(text string, start int) int {
	stack := make([]byte, 0, 4)
	inString := false
	escaped := false
	for i := start; i < len(text); i++ {
		ch := text[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			switch ch {
			case '\\':
				escaped = true
			case '"':
				inString = false
			}
			continue
		}
		switch ch {
		case '"':
			inString = true
		case '{', '[':
			stack = append(stack, ch)
		case '}', ']':
			if len(stack) == 0 {
				return 0
			}
			open := stack[len(stack)-1]
			if (ch == '}' && open != '{') || (ch == ']' && open != '[') {
				return 0
			}
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				return i + 1
			}
		}
	}
	return 0
}

// validateSchemaValue 返回不合 schema 的问题列表；空列表表示通过。
func validateSchemaValue(value any, schema map[string]any, path string) []string {
	var problems []string
	if types, ok := schema["type"]; ok && !matchesJSONType(value, types) {
		return []string{fmt.Sprintf("%s: expected type %v, got %s", path, types, jsonTypeName(value))}
	}
	if expected, ok := schema["enum"]; ok {
		if options, ok := expected.([]any); ok {
			matched := false
			for _, option := range options {
				if reflect.DeepEqual(option, value) {
					matched = true
					break
				}
			}
			if !matched {
				problems = append(problems, fmt.Sprintf("%s: value %v is not in enum", path, value))
			}
		}
	}
	if alternatives, ok := schema["anyOf"]; ok {
		if list, ok := alternatives.([]any); ok && len(list) > 0 {
			matched := false
			for _, alternative := range list {
				if sub, ok := alternative.(map[string]any); ok {
					if len(validateSchemaValue(value, sub, path)) == 0 {
						matched = true
						break
					}
				}
			}
			if !matched {
				problems = append(problems, fmt.Sprintf("%s: value does not match anyOf", path))
			}
		}
	}
	switch typed := value.(type) {
	case map[string]any:
		problems = append(problems, validateObjectSchema(typed, schema, path)...)
	case []any:
		problems = append(problems, validateArraySchema(typed, schema, path)...)
	case string:
		problems = append(problems, validateStringSchema(typed, schema, path)...)
	case float64:
		problems = append(problems, validateNumberSchema(typed, schema, path)...)
	}
	return problems
}

func validateObjectSchema(value map[string]any, schema map[string]any, path string) []string {
	var problems []string
	if required, ok := schema["required"].([]any); ok {
		for _, name := range required {
			key, ok := name.(string)
			if !ok {
				continue
			}
			if _, present := value[key]; !present {
				problems = append(problems, fmt.Sprintf("%s: missing required property %q", path, key))
			}
		}
	}
	properties, _ := schema["properties"].(map[string]any)
	for key, propertySchema := range properties {
		propertyValue, present := value[key]
		if !present {
			continue
		}
		if sub, ok := propertySchema.(map[string]any); ok {
			problems = append(problems, validateSchemaValue(propertyValue, sub, path+"."+key)...)
		}
	}
	if additional, ok := schema["additionalProperties"]; ok {
		if allowed, isBool := additional.(bool); isBool && !allowed {
			for key := range value {
				if _, declared := properties[key]; !declared {
					problems = append(problems, fmt.Sprintf("%s: unexpected property %q", path, key))
				}
			}
		} else if sub, isSchema := additional.(map[string]any); isSchema {
			for key, propertyValue := range value {
				if _, declared := properties[key]; declared {
					continue
				}
				problems = append(problems, validateSchemaValue(propertyValue, sub, path+"."+key)...)
			}
		}
	}
	return problems
}

func validateArraySchema(value []any, schema map[string]any, path string) []string {
	var problems []string
	if minimum, ok := schemaNumber(schema["minItems"]); ok && float64(len(value)) < minimum {
		problems = append(problems, fmt.Sprintf("%s: expected at least %v items, got %d", path, minimum, len(value)))
	}
	if maximum, ok := schemaNumber(schema["maxItems"]); ok && float64(len(value)) > maximum {
		problems = append(problems, fmt.Sprintf("%s: expected at most %v items, got %d", path, maximum, len(value)))
	}
	if itemSchema, ok := schema["items"].(map[string]any); ok {
		for i, item := range value {
			problems = append(problems, validateSchemaValue(item, itemSchema, fmt.Sprintf("%s[%d]", path, i))...)
		}
	}
	return problems
}

func validateStringSchema(value string, schema map[string]any, path string) []string {
	var problems []string
	if minimum, ok := schemaNumber(schema["minLength"]); ok && float64(len([]rune(value))) < minimum {
		problems = append(problems, fmt.Sprintf("%s: string shorter than %v", path, minimum))
	}
	if maximum, ok := schemaNumber(schema["maxLength"]); ok && float64(len([]rune(value))) > maximum {
		problems = append(problems, fmt.Sprintf("%s: string longer than %v", path, maximum))
	}
	return problems
}

func validateNumberSchema(value float64, schema map[string]any, path string) []string {
	var problems []string
	if minimum, ok := schemaNumber(schema["minimum"]); ok && value < minimum {
		problems = append(problems, fmt.Sprintf("%s: %v is below minimum %v", path, value, minimum))
	}
	if maximum, ok := schemaNumber(schema["maximum"]); ok && value > maximum {
		problems = append(problems, fmt.Sprintf("%s: %v is above maximum %v", path, value, maximum))
	}
	return problems
}

func schemaNumber(raw any) (float64, bool) {
	switch typed := raw.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	default:
		return 0, false
	}
}

func matchesJSONType(value any, types any) bool {
	switch typed := types.(type) {
	case string:
		return matchesJSONTypeName(value, typed)
	case []any:
		for _, item := range typed {
			if name, ok := item.(string); ok && matchesJSONTypeName(value, name) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

func matchesJSONTypeName(value any, name string) bool {
	switch name {
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "null":
		return value == nil
	case "number":
		_, ok := value.(float64)
		return ok
	case "integer":
		number, ok := value.(float64)
		return ok && math.Trunc(number) == number
	default:
		return true
	}
}

func jsonTypeName(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case bool:
		return "boolean"
	case float64:
		return "number"
	default:
		return fmt.Sprintf("%T", value)
	}
}

// StructuredRetryPrompt 是 strict 校验失败后追加给子 agent 的纠正指令。
func StructuredRetryPrompt(schema string, problem string) string {
	return "Your report does not match the required output schema (" + problem + "). " +
		"Reply again, ending with JSON that matches this schema and no other trailing text:\n" + schema
}
