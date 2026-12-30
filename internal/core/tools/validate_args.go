// 文件用途：工具调用参数校验：按工具自己的参数 schema 校验到声明的深度，
// 一次报出全部问题并给出期望形状；被拒调用只有能自我修正才有意义，
// 所以每个问题都点名路径、到达的值与期望类型。
//
// 来源：core/tools/validateArgs.ts
package tools

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const maxValueLength = 80

func actualType(value any) string {
	if value == nil {
		return "null"
	}
	switch v := value.(type) {
	case []any:
		return "array"
	case map[string]any:
		return "object"
	case string:
		return "string"
	case bool:
		return "boolean"
	case float64:
		if !math.IsInf(v, 0) && !math.IsNaN(v) && v == math.Trunc(v) {
			return "integer"
		}
		return "number"
	case float32:
		if float64(v) == math.Trunc(float64(v)) {
			return "integer"
		}
		return "number"
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return "integer"
	case json.Number:
		text := v.String()
		if !strings.ContainsAny(text, ".eE") {
			return "integer"
		}
		return "number"
	default:
		return "undefined"
	}
}

func showValue(value any) string {
	text := ""
	if encoded, err := json.Marshal(value); err == nil {
		text = string(encoded)
	} else {
		text = fmt.Sprint(value)
	}
	runes := []rune(text)
	if len(runes) > maxValueLength {
		return string(runes[:maxValueLength]) + "..."
	}
	return text
}

func typeProblem(expected string, value any) string {
	sent := actualType(value)
	switch expected {
	case "integer":
		if sent == "integer" {
			return ""
		}
		return "expected an integer, got " + sent
	case "number":
		if sent == "integer" || sent == "number" {
			return ""
		}
		return "expected a number, got " + sent
	case "string":
		if sent == "string" {
			return ""
		}
		return "expected a string, got " + sent
	case "boolean":
		if sent == "boolean" {
			return ""
		}
		return "expected a boolean, got " + sent
	case "array":
		if sent == "array" {
			return ""
		}
		return "expected an array, got " + sent
	case "object":
		if sent == "object" {
			return ""
		}
		return "expected an object, got " + sent
	default:
		// 本读取器不认识的 schema（anyOf、$ref、缺 type）不构成对调用的否决。
		return ""
	}
}

func editDistance(a, b string) int {
	ar, br := []rune(a), []rune(b)
	columns := len(br) + 1
	previous := make([]int, columns)
	for i := range previous {
		previous[i] = i
	}
	for i := 1; i <= len(ar); i++ {
		current := make([]int, columns)
		current[0] = i
		for j := 1; j < columns; j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			current[j] = min3(previous[j]+1, current[j-1]+1, previous[j-1]+cost)
		}
		previous = current
	}
	return previous[len(br)]
}

func min3(a, b, c int) int {
	if b < a {
		a = b
	}
	if c < a {
		a = c
	}
	return a
}

// closestTo 找出最可能的拼写错误键名：常见坏调用是思路对、键名错，修法只差一个词。
func closestTo(name string, sent []string) string {
	wanted := strings.ToLower(name)
	best := ""
	bestDistance := max(3, (len([]rune(name))+2)/3)
	for _, key := range sent {
		lower := strings.ToLower(key)
		// "path" 与工具用的 "filepath" 是同一参数的不同写法，单靠编辑距离看不出来。
		if lower != wanted && (strings.Contains(wanted, lower) || strings.Contains(lower, wanted)) {
			return key
		}
		distance := editDistance(wanted, lower)
		if distance > 0 && distance <= bestDistance {
			best = key
			bestDistance = distance
		}
	}
	return best
}

func argLabel(path, name string) string {
	if path != "" {
		return fmt.Sprintf("\"%s.%s\"", path, name)
	}
	return fmt.Sprintf("\"%s\"", name)
}

func issuesForObject(schema schemaLike, value map[string]any, path string, issues *[]string) {
	for _, name := range schema.required {
		sent, ok := value[name]
		if ok && sent != nil {
			continue
		}
		near := closestTo(name, mapKeys(value))
		suffix := ""
		if near != "" {
			suffix = fmt.Sprintf(" (a value arrived as \"%s\" - this tool names it \"%s\")", near, name)
		}
		*issues = append(*issues, fmt.Sprintf("%s: required by this tool and not sent%s", argLabel(path, name), suffix))
	}

	names := make([]string, 0, len(schema.properties))
	for name := range schema.properties {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		expected := schema.properties[name]
		sent, ok := value[name]
		if !ok || sent == nil {
			continue
		}
		at := name
		if path != "" {
			at = path + "." + name
		}
		if problem := typeProblem(expected.Type, sent); problem != "" {
			*issues = append(*issues, fmt.Sprintf("%s: %s (%s)", argLabel(path, name), problem, showValue(sent)))
			continue
		}
		if len(expected.Enum) > 0 {
			if text, isString := sent.(string); isString {
				allowed := false
				for _, option := range expected.Enum {
					if option == text {
						allowed = true
						break
					}
				}
				if !allowed {
					quoted := make([]string, len(expected.Enum))
					for i, option := range expected.Enum {
						quoted[i] = fmt.Sprintf("\"%s\"", option)
					}
					*issues = append(*issues, fmt.Sprintf("%s: %s is not one of %s", argLabel(path, name), showValue(sent), strings.Join(quoted, ", ")))
					continue
				}
			}
		}
		if expected.Type == "array" && expected.Items != nil {
			if items, ok := sent.([]any); ok {
				itemSchema := expected.Items
				for index, item := range items {
					itemPath := fmt.Sprintf("%s[%d]", at, index)
					if problem := typeProblem(itemSchema.Type, item); problem != "" {
						*issues = append(*issues, fmt.Sprintf("%s: %s (%s)", itemPath, problem, showValue(item)))
						continue
					}
					if itemSchema.Properties != nil {
						if object, isObject := item.(map[string]any); isObject {
							issuesForObject(schemaLike{properties: itemSchema.Properties, required: itemSchema.Required}, object, itemPath, issues)
						}
					}
				}
				continue
			}
		}
		if expected.Type == "object" && expected.Properties != nil {
			if object, isObject := sent.(map[string]any); isObject {
				issuesForObject(schemaLike{properties: expected.Properties, required: expected.Required}, object, at, issues)
			}
		}
	}
}

type schemaLike struct {
	properties map[string]ParameterSchema
	required   []string
}

func mapKeys(value map[string]any) []string {
	keys := make([]string, 0, len(value))
	for key := range value {
		keys = append(keys, key)
	}
	return keys
}

// FindArgIssues 返回参数与 schema 的全部不符项。
func FindArgIssues(parameters ToolParametersSchema, args any) []string {
	object, ok := args.(map[string]any)
	if !ok {
		return []string{fmt.Sprintf("arguments must be a single JSON object, got %s (%s)", actualType(args), showValue(args))}
	}
	issues := []string{}
	issuesForObject(schemaLike{properties: parameters.Properties, required: parameters.Required}, object, "", &issues)
	return issues
}

func describeValue(schema ParameterSchema) string {
	if schema.Type == "object" && schema.Properties != nil {
		return "{" + describeProperties(schema.Properties, schema.Required) + "}"
	}
	if schema.Type == "array" {
		if schema.Items != nil && schema.Items.Type == "object" && schema.Items.Properties != nil {
			nested := ParameterSchema{Type: "object", Properties: schema.Items.Properties, Required: schema.Items.Required}
			inner := describeValue(nested)
			if len(inner) >= 2 {
				inner = inner[1 : len(inner)-1]
			}
			return "[{" + inner + "}]"
		}
		if schema.Items != nil {
			if schema.Items.Type == "" {
				return "[unknown]"
			}
			return "[" + schema.Items.Type + "]"
		}
		return "[unknown]"
	}
	if len(schema.Enum) > 0 {
		quoted := make([]string, len(schema.Enum))
		for i, option := range schema.Enum {
			quoted[i] = fmt.Sprintf("\"%s\"", option)
		}
		return strings.Join(quoted, "|")
	}
	if schema.Type == "" {
		return "unknown"
	}
	return schema.Type
}

func describeProperties(properties map[string]ParameterSchema, requiredList []string) string {
	required := make(map[string]struct{}, len(requiredList))
	for _, name := range requiredList {
		required[name] = struct{}{}
	}
	names := make([]string, 0, len(properties))
	for name := range properties {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, name := range names {
		marker := "?"
		if _, ok := required[name]; ok {
			marker = ""
		}
		parts = append(parts, fmt.Sprintf("\"%s\"%s: %s", name, marker, describeValue(properties[name])))
	}
	return strings.Join(parts, ", ")
}

// DescribeExpectedArgs 用一行描述工具期望的参数形状，方便下一次调用照抄。
func DescribeExpectedArgs(parameters ToolParametersSchema) string {
	return "{" + describeProperties(parameters.Properties, parameters.Required) + "}"
}

// ValidateToolCallArgs 按工具参数 schema 校验调用参数，不符则一次性抛出全部问题。
func ValidateToolCallArgs(toolCall ToolCall, tool Tool) error {
	issues := FindArgIssues(tool.Parameters, toolCall.Arguments)
	if len(issues) == 0 {
		return nil
	}
	return util.NewTntError(
		util.TntErrorReasonInvalidToolArgs,
		fmt.Sprintf("Invalid arguments for tool \"%s\":\n- %s\nExpected: %s\nNext step: fix the fields named above and send the call again with the shape shown.",
			toolCall.Name, strings.Join(issues, "\n- "), DescribeExpectedArgs(tool.Parameters)),
	)
}
