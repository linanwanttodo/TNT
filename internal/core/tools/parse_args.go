// 工具调用参数解析与类型校验：JSON 解析、按 schema 强制字符串化、以及各类取值 helper。
// 来源：core/tools/parseArgs.ts
package tools

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// SafeParseToolCallArgs 解析流式工具调用的 arguments；解析失败返回空对象。
func SafeParseToolCallArgs(toolCall *core.ToolCallDelta) map[string]any {
	if toolCall == nil || toolCall.Function == nil {
		return map[string]any{}
	}
	raw := strings.TrimSpace(toolCall.Function.Arguments)
	if raw == "" {
		raw = "{}"
	}
	var parsed any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return map[string]any{}
	}
	if obj, ok := parsed.(map[string]any); ok {
		return obj
	}
	// TS 返回 JSON.parse 的任意结果，但工具参数始终是对象；非对象按空对象处理。
	return map[string]any{}
}

// CoerceArgsToSchema 把 schema 声明为 string 但被 JSON 解析成对象/数组的参数重新序列化为字符串。
// 返回新 map，不修改入参（对应 TS 的浅拷贝）。
func CoerceArgsToSchema(args map[string]any, schema map[string]any) map[string]any {
	if schema == nil {
		return args
	}
	properties, ok := schema["properties"].(map[string]any)
	if !ok || properties == nil {
		return args
	}
	coerced := make(map[string]any, len(args))
	for k, v := range args {
		coerced[k] = v
	}
	for key, value := range coerced {
		propSchema, ok := properties[key].(map[string]any)
		if !ok || propSchema == nil {
			continue
		}
		if propSchema["type"] != "string" {
			continue
		}
		if value == nil {
			continue
		}
		switch value.(type) {
		case map[string]any, []any:
			if encoded, err := json.Marshal(value); err == nil {
				coerced[key] = string(encoded)
			}
		}
	}
	return coerced
}

func requiredStringArgMessage(argName string, allowEmpty bool) string {
	suffix := " and must not be empty or whitespace-only"
	if allowEmpty {
		suffix = ""
	}
	return fmt.Sprintf("`%s` argument is required%s. (type string)", argName, suffix)
}

// GetStringArg 取必填字符串参数；对象值会序列化回字符串以恢复被 JSON.parse 拆开的文本。
func GetStringArg(args map[string]any, argName string, allowEmpty bool) (string, error) {
	if args == nil {
		return "", errors.New(requiredStringArgMessage(argName, allowEmpty))
	}
	value, present := args[argName]
	if !present {
		return "", errors.New(requiredStringArgMessage(argName, allowEmpty))
	}
	if value != nil {
		switch value.(type) {
		case map[string]any, []any:
			if encoded, err := json.Marshal(value); err == nil {
				return string(encoded), nil
			}
		}
	}
	text, ok := value.(string)
	if !ok {
		return "", errors.New(requiredStringArgMessage(argName, allowEmpty))
	}
	if !allowEmpty && strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("Argument %s must not be empty or whitespace-only", argName)
	}
	return text, nil
}

// GetOptionalStringArg 取可选字符串参数；缺省时 ok=false。
func GetOptionalStringArg(args map[string]any, argName string, allowEmpty bool) (string, bool, error) {
	if args == nil {
		return "", false, nil
	}
	if _, present := args[argName]; !present {
		return "", false, nil
	}
	value, err := GetStringArg(args, argName, allowEmpty)
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

// parseJSInt 模拟 JS 的 parseInt(value, 10)：跳过前导空白，取可选符号与连续数字前缀。
func parseJSInt(value string) (int64, bool) {
	s := strings.TrimLeft(value, " \t\n\r\v\f")
	sign := int64(1)
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		if s[i] == '-' {
			sign = -1
		}
		i++
	}
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == start {
		return 0, false
	}
	n, err := strconv.ParseInt(s[start:i], 10, 64)
	if err != nil {
		return 0, false
	}
	return sign * n, true
}

// GetNumberArg 取数字参数；字符串按 parseInt 规则解析，数值向下取整。
func GetNumberArg(args map[string]any, argName string) (int64, error) {
	if args == nil {
		return 0, fmt.Errorf("Argument `%s` is required (type number)", argName)
	}
	value, present := args[argName]
	if !present {
		return 0, fmt.Errorf("Argument `%s` is required (type number)", argName)
	}
	switch v := value.(type) {
	case string:
		parsed, ok := parseJSInt(v)
		if !ok {
			return 0, fmt.Errorf("Argument `%s` must be a valid number", argName)
		}
		return parsed, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, fmt.Errorf("Argument `%s` must be a valid number", argName)
		}
		return int64(math.Floor(v)), nil
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, fmt.Errorf("Argument `%s` must be a valid number", argName)
		}
		return int64(math.Floor(f)), nil
	case int:
		return int64(v), nil
	case int64:
		return v, nil
	case int32:
		return int64(v), nil
	case json.Number:
		if f, err := v.Float64(); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return int64(math.Floor(f)), nil
		}
		return 0, fmt.Errorf("Argument `%s` must be a valid number", argName)
	default:
		return 0, fmt.Errorf("Argument `%s` must be a valid number", argName)
	}
}

// GetBooleanArg 取布尔参数；字符串 "true"/"false"（不区分大小写）也接受。
// 选填且缺省时返回 nil。
func GetBooleanArg(args map[string]any, argName string, required bool) (*bool, error) {
	if args == nil {
		if required {
			return nil, fmt.Errorf("Argument `%s` is required (type boolean)", argName)
		}
		return nil, nil
	}
	value, present := args[argName]
	if !present {
		if required {
			return nil, fmt.Errorf("Argument `%s` is required (type boolean)", argName)
		}
		return nil, nil
	}
	if s, ok := value.(string); ok {
		switch strings.ToLower(s) {
		case "false":
			v := false
			return &v, nil
		case "true":
			v := true
			return &v, nil
		}
	}
	if b, ok := value.(bool); ok {
		return &b, nil
	}
	return nil, fmt.Errorf("Argument `%s` must be a boolean true or false", argName)
}
