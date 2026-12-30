// 把任意 error/对象安全格式化成可读字符串。
//
// 来源：core/utils/formatError.ts
package utils

import (
	"encoding/json"
	"fmt"
	"strings"
)

// FormatError 把 error、字符串、对象按可读、不抛异常的方式格式化。
func FormatError(err any) string {
	if e, ok := err.(error); ok {
		return e.Error()
	}
	if s, ok := err.(string); ok {
		return s
	}
	switch v := err.(type) {
	case nil:
		return "null"
	case bool:
		if v {
			return "true"
		}
		return "false"
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return fmt.Sprint(v)
	}

	if err != nil {
		// 依次尝试常见错误属性：message > error > details > description。
		if message, ok := valueField(err, "message"); ok {
			if s, ok := message.(string); ok && s != "" {
				return s
			}
		}
		if nested, ok := valueField(err, "error"); ok && nested != nil {
			return FormatError(nested)
		}
		if details, ok := valueField(err, "details"); ok && details != nil {
			return FormatError(details)
		}
		if description, ok := valueField(err, "description"); ok {
			if s, ok := description.(string); ok && s != "" {
				return s
			}
		}
		if code, ok := valueField(err, "code"); ok {
			if syscall, ok2 := valueField(err, "syscall"); ok2 && syscall != nil {
				return fmt.Sprintf("Network error: %v in %v", code, syscall)
			}
		}
		if list, ok := valueField(err, "errors"); ok {
			if joined, ok := arrayOfStrings(list); ok {
				return strings.Join(joined, ", ")
			}
		}
		data, marshalErr := json.Marshal(err)
		if marshalErr == nil {
			return string(data)
		}
		return "An error occurred: [object Object]"
	}
	return fmt.Sprint(err)
}

// FormatAnthropicError 把 Anthropic 的字符串化 JSON 错误格式化成更友好的文本。
func FormatAnthropicError(err any) string {
	const prefix = "Anthropic:"
	if e, ok := err.(error); ok {
		message := e.Error()
		if strings.Contains(message, "authentication_error") && strings.Contains(message, "invalid x-api-key") {
			return prefix + " Invalid API key"
		}
		return prefix + " " + message
	}
	if err == nil {
		return prefix + " undefined"
	}
	return prefix + " " + stringifyValue(err)
}
