// `agent(prompt, { schema })` 用的 JSON Schema 最小子集校验器。
//
// 支持的关键字：type（单个或数组；string / number / integer / boolean /
// object / array / null）、enum、const、required、properties、
// additionalProperties（布尔或 schema）、items（对每个元素应用单个 schema）、
// minimum、maximum、minLength、minItems、maxItems。未知关键字被忽略，
// 这样脚本可以为宿主/模型携带更丰富的 schema 而不破坏校验。
// 布尔 schema 也被遵守（true 接受，false 拒绝）。
//
// 来源：core/workflow/schema.ts
package workflow

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
)

func isPlainObject(value any) (map[string]any, bool) {
	object, ok := value.(map[string]any)
	return object, ok
}

func jsNumber(value any) (float64, bool) {
	switch n := value.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

// typeOf 对应 JS 的 typeof 加数组/整数细分。
func typeOf(value any) string {
	if value == nil {
		return "null"
	}
	if _, ok := value.([]any); ok {
		return "array"
	}
	if n, ok := jsNumber(value); ok {
		if !math.IsNaN(n) && !math.IsInf(n, 0) && math.Trunc(n) == n {
			return "integer"
		}
		return "number"
	}
	switch value.(type) {
	case string:
		return "string"
	case bool:
		return "boolean"
	}
	return "object"
}

func matchesType(value any, want string) bool {
	actual := typeOf(value)
	if want == "number" {
		return actual == "number" || actual == "integer"
	}
	return actual == want
}

func deepEqual(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if na, ok := jsNumber(a); ok {
		if nb, ok := jsNumber(b); ok {
			return na == nb
		}
		return false
	}
	if sa, ok := a.(string); ok {
		sb, ok := b.(string)
		return ok && sa == sb
	}
	if ba, ok := a.(bool); ok {
		bb, ok := b.(bool)
		return ok && ba == bb
	}
	if arrayA, ok := a.([]any); ok {
		arrayB, ok := b.([]any)
		if !ok || len(arrayA) != len(arrayB) {
			return false
		}
		for i := range arrayA {
			if !deepEqual(arrayA[i], arrayB[i]) {
				return false
			}
		}
		return true
	}
	if objectA, ok := a.(map[string]any); ok {
		objectB, ok := b.(map[string]any)
		if !ok || len(objectA) != len(objectB) {
			return false
		}
		for key, valueA := range objectA {
			valueB, exists := objectB[key]
			if !exists || !deepEqual(valueA, valueB) {
				return false
			}
		}
		return true
	}
	return false
}

func jsonStringify(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(data)
}

func validateConstAndEnum(value any, schema map[string]any, path string, errors *[]string) {
	if constant, ok := schema["const"]; ok && !deepEqual(value, constant) {
		*errors = append(*errors, fmt.Sprintf("%s: expected const %s", path, jsonStringify(constant)))
	}
	if enum, ok := schema["enum"].([]any); ok {
		matched := false
		for _, candidate := range enum {
			if deepEqual(value, candidate) {
				matched = true
				break
			}
		}
		if !matched {
			*errors = append(*errors, fmt.Sprintf("%s: expected one of %s, got %s", path, jsonStringify(schema["enum"]), jsonStringify(value)))
		}
	}
}

// validateType 在类型不匹配时返回 false。
func validateType(value any, schema map[string]any, path string, errors *[]string) bool {
	var types []string
	if single, ok := schema["type"].(string); ok {
		types = []string{single}
	} else if list, ok := schema["type"].([]any); ok {
		for _, entry := range list {
			if text, ok := entry.(string); ok {
				types = append(types, text)
			}
		}
	} else {
		return true
	}
	if len(types) == 0 {
		return true
	}
	for _, want := range types {
		if matchesType(value, want) {
			return true
		}
	}
	*errors = append(*errors, fmt.Sprintf("%s: expected type %s, got %s", path, strings.Join(types, " | "), typeOf(value)))
	return false
}

func validateNumericBounds(value any, schema map[string]any, path string, errors *[]string) {
	number, ok := jsNumber(value)
	if !ok {
		return
	}
	if minimum, ok := jsNumber(schema["minimum"]); ok && number < minimum {
		*errors = append(*errors, fmt.Sprintf("%s: %s < minimum %s", path, formatNumber(number), formatNumber(minimum)))
	}
	if maximum, ok := jsNumber(schema["maximum"]); ok && number > maximum {
		*errors = append(*errors, fmt.Sprintf("%s: %s > maximum %s", path, formatNumber(number), formatNumber(maximum)))
	}
}

func formatNumber(value float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%f", value), "0"), ".")
}

func validateStringLength(value any, schema map[string]any, path string, errors *[]string) {
	text, ok := value.(string)
	if !ok {
		return
	}
	if minLength, ok := jsNumber(schema["minLength"]); ok && float64(len([]rune(text))) < minLength {
		*errors = append(*errors, fmt.Sprintf("%s: string shorter than minLength %s", path, formatNumber(minLength)))
	}
}

func validateArrayItems(value any, schema map[string]any, path string, errors *[]string) {
	items, ok := value.([]any)
	if !ok {
		return
	}
	if minItems, ok := jsNumber(schema["minItems"]); ok && float64(len(items)) < minItems {
		*errors = append(*errors, fmt.Sprintf("%s: fewer than minItems %s", path, formatNumber(minItems)))
	}
	if maxItems, ok := jsNumber(schema["maxItems"]); ok && float64(len(items)) > maxItems {
		*errors = append(*errors, fmt.Sprintf("%s: more than maxItems %s", path, formatNumber(maxItems)))
	}
	if itemSchema, ok := schema["items"]; ok && itemSchema != nil {
		for index, item := range items {
			*errors = append(*errors, validateAgainstSchema(item, itemSchema, fmt.Sprintf("%s[%d]", path, index))...)
		}
	}
}

func validateAdditionalProperties(value map[string]any, schema map[string]any, properties map[string]any, path string, errors *[]string) {
	additional, present := schema["additionalProperties"]
	if !present {
		return
	}
	if allowed, ok := additional.(bool); ok && !allowed {
		for key := range value {
			if _, declared := properties[key]; !declared {
				*errors = append(*errors, fmt.Sprintf("%s: additional property %q not allowed", path, key))
			}
		}
		return
	}
	if object, ok := isPlainObject(additional); ok {
		for key, entry := range value {
			if _, declared := properties[key]; !declared {
				*errors = append(*errors, validateAgainstSchema(entry, object, path+"."+key)...)
			}
		}
	}
}

func validateObjectProperties(value any, schema map[string]any, path string, errors *[]string) {
	object, ok := value.(map[string]any)
	if !ok {
		return
	}
	properties, ok := isPlainObject(schema["properties"])
	if !ok {
		properties = map[string]any{}
	}
	if required, ok := schema["required"].([]any); ok {
		for _, key := range required {
			name, ok := key.(string)
			if !ok {
				continue
			}
			if _, present := object[name]; !present {
				*errors = append(*errors, fmt.Sprintf("%s: missing required property %q", path, name))
			}
		}
	}
	for key, propertySchema := range properties {
		if entry, present := object[key]; present {
			*errors = append(*errors, validateAgainstSchema(entry, propertySchema, path+"."+key)...)
		}
	}
	validateAdditionalProperties(object, schema, properties, path, errors)
}

// ValidateAgainstSchema 用 schema 校验 value；返回人类可读的错误（带 JSON
// 路径式位置），空切片表示通过。
func ValidateAgainstSchema(value any, schema any) []string {
	return validateAgainstSchema(value, schema, "$")
}

func validateAgainstSchema(value any, schema any, path string) []string {
	if schema == nil {
		return nil
	}
	if allowed, ok := schema.(bool); ok {
		if allowed {
			return nil
		}
		return []string{fmt.Sprintf("%s: value not allowed", path)}
	}
	object, ok := isPlainObject(schema)
	if !ok {
		return []string{fmt.Sprintf("%s: invalid schema (expected object)", path)}
	}
	errors := []string{}
	validateConstAndEnum(value, object, path, &errors)
	if !validateType(value, object, path, &errors) {
		// 类型不匹配后再查其它关键字只会增加噪音。
		return errors
	}
	validateNumericBounds(value, object, path, &errors)
	validateStringLength(value, object, path, &errors)
	validateArrayItems(value, object, path, &errors)
	validateObjectProperties(value, object, path, &errors)
	return errors
}

var fencedJSON = regexp.MustCompile("(?s)```(?:json)?\\s*\\n(.*?)```")

// ExtractJSONFromText 尽力从代理文本里提取 JSON：整段文本、```json 代码块，
// 或第一个括号平衡的对象/数组子串；都解析不了时 ok 为 false。
func ExtractJSONFromText(text string) (value any, ok bool) {
	trimmed := strings.TrimSpace(text)
	var parsed any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
		return parsed, true
	}

	if match := fencedJSON.FindStringSubmatch(trimmed); match != nil {
		var fromFence any
		if err := json.Unmarshal([]byte(strings.TrimSpace(match[1])), &fromFence); err == nil {
			return fromFence, true
		}
	}

	for start := 0; start < len(trimmed); start++ {
		open := trimmed[start]
		if open != '{' && open != '[' {
			continue
		}
		closeCh := byte(']')
		if open == '{' {
			closeCh = '}'
		}
		depth := 0
		inString := false
		escaped := false
		for i := start; i < len(trimmed); i++ {
			ch := trimmed[i]
			if inString {
				if escaped {
					escaped = false
				} else if ch == '\\' {
					escaped = true
				} else if ch == '"' {
					inString = false
				}
				continue
			}
			if ch == '"' {
				inString = true
			} else if ch == open {
				depth++
			} else if ch == closeCh {
				depth--
				if depth == 0 {
					var candidate any
					if err := json.Unmarshal([]byte(trimmed[start:i+1]), &candidate); err == nil {
						return candidate, true
					}
					break
				}
			}
		}
	}
	return nil, false
}
