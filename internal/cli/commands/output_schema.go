// --output-schema 的 JSON Schema 校验：只支持能真正强制检查的关键字，
// 用了不支持关键字的 schema 在加载时就被拒绝，而不是“半检查”。
//
// 来源：extensions/cli/src/commands/outputSchema.ts
package commands

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// OutputSchemaError 是 schema 加载与校验失败的错误。
type OutputSchemaError struct {
	Message string
}

func (e *OutputSchemaError) Error() string { return e.Message }

// supportedKeywords 是这个校验器会强制检查的 JSON Schema 关键字。
var supportedKeywords = map[string]struct{}{
	"type":                 {},
	"enum":                 {},
	"const":                {},
	"required":             {},
	"properties":           {},
	"additionalProperties": {},
	"items":                {},
	"minItems":             {},
	"maxItems":             {},
	"minLength":            {},
	"maxLength":            {},
	"pattern":              {},
	"minimum":              {},
	"maximum":              {},
}

// annotationKeywords 是只给人或工具看、检查时忽略的注解关键字。
var annotationKeywords = map[string]struct{}{
	"$schema":     {},
	"$id":         {},
	"title":       {},
	"description": {},
	"default":     {},
	"examples":    {},
	"$comment":    {},
}

// specKeywords 是 JSON Schema 规范里有、但该校验器不实现的关键字。
var specKeywords = map[string]struct{}{
	"$ref":              {},
	"$defs":             {},
	"definitions":       {},
	"oneOf":             {},
	"anyOf":             {},
	"allOf":             {},
	"not":               {},
	"if":                {},
	"then":              {},
	"else":              {},
	"patternProperties": {},
	"dependencies":      {},
	"dependentRequired": {},
	"dependentSchemas":  {},
	"contains":          {},
	"propertyNames":     {},
	"prefixItems":       {},
	"uniqueItems":       {},
	"multipleOf":        {},
	"exclusiveMinimum":  {},
	"exclusiveMaximum":  {},
}

func assertSupported(schema any, path string, problems *[]string) {
	record, ok := schema.(map[string]any)
	if !ok {
		return
	}
	for key := range record {
		if _, ok := supportedKeywords[key]; ok {
			continue
		}
		if _, ok := annotationKeywords[key]; ok {
			continue
		}
		if _, ok := specKeywords[key]; ok {
			*problems = append(*problems, i18n.T("outputSchema.unsupportedKeyword", map[string]any{"path": path, "key": key}))
		}
	}
	if pattern, ok := record["pattern"]; ok && pattern != nil {
		if text, ok := pattern.(string); ok {
			if _, err := regexp.Compile(text); err != nil {
				*problems = append(*problems, i18n.T("outputSchema.invalidPattern", map[string]any{"path": path}))
			}
		}
	}
	if properties, ok := record["properties"].(map[string]any); ok {
		for name, child := range properties {
			assertSupported(child, fmt.Sprintf("%s.properties.%s", path, name), problems)
		}
	}
	if items, ok := record["items"]; ok && items != nil {
		assertSupported(items, fmt.Sprintf("%s.items", path), problems)
	}
}

// LoadOutputSchema 读取并解析 schema 文件，拒绝这个校验器无法强制的 schema。
func LoadOutputSchema(filePath string) (any, error) {
	if _, err := os.Stat(filePath); err != nil && os.IsNotExist(err) {
		return nil, &OutputSchemaError{Message: i18n.T("outputSchema.fileNotFound", map[string]any{"path": filePath})}
	}
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return nil, &OutputSchemaError{Message: i18n.T("outputSchema.invalidJSON", map[string]any{"path": filePath, "message": err.Error()})}
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, &OutputSchemaError{Message: i18n.T("outputSchema.invalidJSON", map[string]any{"path": filePath, "message": err.Error()})}
	}
	problems := []string{}
	assertSupported(parsed, "$", &problems)
	if len(problems) > 0 {
		return nil, &OutputSchemaError{Message: i18n.T("outputSchema.unsupportedKeywords", map[string]any{"path": filePath, "keywords": strings.Join(problems, "\n- ")})}
	}
	return parsed, nil
}

func schemaTypeName(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case []any:
		return "array"
	case map[string]any:
		return "object"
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

func matchesType(value any, typeName string) bool {
	switch typeName {
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "integer":
		number, ok := value.(float64)
		return ok && !math.IsInf(number, 0) && !math.IsNaN(number) && math.Trunc(number) == number
	case "number":
		_, ok := value.(float64)
		return ok
	case "null":
		return value == nil
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	default:
		return false
	}
}

func schemaDeepEqual(a, b any) bool {
	return reflect.DeepEqual(a, b)
}

// checkSchemaType 在类型就不符时返回 false，后续更深的检查只是噪音。
func checkSchemaType(value any, record map[string]any, path string, errorsList *[]string) bool {
	rawType, exists := record["type"]
	if !exists || rawType == nil {
		return true
	}
	types := []string{}
	if list, ok := rawType.([]any); ok {
		for _, item := range list {
			if text, ok := item.(string); ok {
				types = append(types, text)
			}
		}
	} else if text, ok := rawType.(string); ok {
		types = append(types, text)
	}
	for _, typeName := range types {
		if matchesType(value, typeName) {
			return true
		}
	}
	*errorsList = append(*errorsList, i18n.T("outputSchema.typeMismatch", map[string]any{"path": path, "expected": strings.Join(types, " or "), "actual": schemaTypeName(value)}))
	return false
}

func checkEnumAndConst(value any, record map[string]any, path string, errorsList *[]string) {
	if allowedList, ok := record["enum"].([]any); ok {
		matched := false
		for _, allowed := range allowedList {
			if schemaDeepEqual(value, allowed) {
				matched = true
				break
			}
		}
		if !matched {
			*errorsList = append(*errorsList, i18n.T("outputSchema.notAllowed", map[string]any{"path": path}))
		}
	}
	if constant, exists := record["const"]; exists && !schemaDeepEqual(value, constant) {
		*errorsList = append(*errorsList, i18n.T("outputSchema.notConst", map[string]any{"path": path}))
	}
}

func checkSchemaObject(obj map[string]any, record map[string]any, path string, errorsList *[]string) {
	if required, ok := record["required"].([]any); ok {
		for _, item := range required {
			key, ok := item.(string)
			if !ok {
				continue
			}
			if _, exists := obj[key]; !exists {
				*errorsList = append(*errorsList, i18n.T("outputSchema.missingRequired", map[string]any{"path": path, "key": key}))
			}
		}
	}
	properties := map[string]any{}
	if declared, ok := record["properties"].(map[string]any); ok {
		properties = declared
	}
	for key, child := range properties {
		if value, exists := obj[key]; exists {
			validateSchemaValue(value, child, fmt.Sprintf("%s.%s", path, key), errorsList)
		}
	}
	if additional, ok := record["additionalProperties"].(bool); ok && !additional {
		for key := range obj {
			if _, exists := properties[key]; !exists {
				*errorsList = append(*errorsList, i18n.T("outputSchema.unexpectedProperty", map[string]any{"path": path, "key": key}))
			}
		}
	}
}

func checkSchemaArray(value []any, record map[string]any, path string, errorsList *[]string) {
	if items, exists := record["items"]; exists && items != nil {
		for index, item := range value {
			validateSchemaValue(item, items, fmt.Sprintf("%s[%d]", path, index), errorsList)
		}
	}
	if minItems, ok := record["minItems"].(float64); ok && float64(len(value)) < minItems {
		*errorsList = append(*errorsList, i18n.T("outputSchema.minItems", map[string]any{"path": path, "count": formatSchemaNumber(minItems)}))
	}
	if maxItems, ok := record["maxItems"].(float64); ok && float64(len(value)) > maxItems {
		*errorsList = append(*errorsList, i18n.T("outputSchema.maxItems", map[string]any{"path": path, "count": formatSchemaNumber(maxItems)}))
	}
}

func checkSchemaString(value string, record map[string]any, path string, errorsList *[]string) {
	// 按码点而不是 UTF-16 单元计数，长度限制对非 ASCII 文本才有意义。
	length := float64(utf8.RuneCountInString(value))
	if minLength, ok := record["minLength"].(float64); ok && length < minLength {
		*errorsList = append(*errorsList, i18n.T("outputSchema.minLength", map[string]any{"path": path, "count": formatSchemaNumber(minLength)}))
	}
	if maxLength, ok := record["maxLength"].(float64); ok && length > maxLength {
		*errorsList = append(*errorsList, i18n.T("outputSchema.maxLength", map[string]any{"path": path, "count": formatSchemaNumber(maxLength)}))
	}
	if pattern, ok := record["pattern"].(string); ok {
		if compiled, err := regexp.Compile(pattern); err == nil && !compiled.MatchString(value) {
			*errorsList = append(*errorsList, i18n.T("outputSchema.patternMismatch", map[string]any{"path": path}))
		}
	}
}

func checkSchemaNumber(value float64, record map[string]any, path string, errorsList *[]string) {
	if minimum, ok := record["minimum"].(float64); ok && value < minimum {
		*errorsList = append(*errorsList, i18n.T("outputSchema.minimum", map[string]any{"path": path, "value": formatSchemaNumber(minimum)}))
	}
	if maximum, ok := record["maximum"].(float64); ok && value > maximum {
		*errorsList = append(*errorsList, i18n.T("outputSchema.maximum", map[string]any{"path": path, "value": formatSchemaNumber(maximum)}))
	}
}

// formatSchemaNumber 渲染 schema 里的数字，整数值不带小数点。
func formatSchemaNumber(value float64) string {
	if math.Trunc(value) == value && math.Abs(value) < 1e15 {
		return fmt.Sprintf("%d", int64(value))
	}
	return fmt.Sprintf("%v", value)
}

func validateSchemaValue(value any, schema any, path string, errorsList *[]string) {
	record, ok := schema.(map[string]any)
	if !ok {
		return
	}
	if !checkSchemaType(value, record, path, errorsList) {
		return
	}
	checkEnumAndConst(value, record, path, errorsList)

	if obj, ok := value.(map[string]any); ok {
		checkSchemaObject(obj, record, path, errorsList)
	}
	if array, ok := value.([]any); ok {
		checkSchemaArray(array, record, path, errorsList)
	}
	if text, ok := value.(string); ok {
		checkSchemaString(text, record, path, errorsList)
	}
	if number, ok := value.(float64); ok {
		checkSchemaNumber(number, record, path, errorsList)
	}
}

// ValidateAgainstSchema 返回响应文本违反 schema 的所有原因；空切片表示符合。
func ValidateAgainstSchema(response string, schema any) []string {
	var parsed any
	if err := json.Unmarshal([]byte(strings.TrimSpace(response)), &parsed); err != nil {
		return []string{i18n.T("outputSchema.invalidResponseJSON", map[string]any{"message": err.Error()})}
	}
	errorsList := []string{}
	validateSchemaValue(parsed, schema, "$", &errorsList)
	return errorsList
}

// EnforceOutputSchema 在响应符合 schema 时原样返回，否则请模型修一次。
// 第二次仍失败就是最终失败：报告运行失败，而不是打印调用方明确说不接受的内容。
func EnforceOutputSchema(
	response string,
	schema any,
	repair func(invalidText string, errorsList []string) (string, error),
) (string, error) {
	firstErrors := ValidateAgainstSchema(response, schema)
	if len(firstErrors) == 0 {
		return response, nil
	}
	repaired, err := repair(response, firstErrors)
	if err != nil {
		return "", err
	}
	secondErrors := ValidateAgainstSchema(repaired, schema)
	if len(secondErrors) == 0 {
		return repaired, nil
	}
	return "", &OutputSchemaError{Message: i18n.T("outputSchema.finalMismatch", map[string]any{"errors": strings.Join(secondErrors, "\n- ")})}
}

// DescribeSchemaForPrompt 返回告诉模型答案形状的提示词块。
func DescribeSchemaForPrompt(schema any) string {
	encoded, _ := json.MarshalIndent(schema, "", "  ")
	return fmt.Sprintf("The final answer of this run must be a single JSON document that conforms to this JSON Schema. Reply with only that JSON document, with no text before or after it.\n```json\n%s\n```", string(encoded))
}
