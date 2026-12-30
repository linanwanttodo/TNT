// 上下文超限错误的识别：各家 provider 的措辞都列在模式表里。
// 没被识别的拒绝会被当成普通 API 失败，回合直接死掉而不是压缩重发；
// 这是 agent 唯一能自己修输入而不是上报的故障类别。
//
// 来源：core/utils/contextLength.ts
package utils

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
)

// contextLengthPatterns 按小写匹配的消息片段，顺序与 TS 一致。
var contextLengthPatterns = []string{
	// Anthropic Claude
	"input length and max_tokens exceed context limit",
	"decrease input length or max_tokens",
	"prompt is too long",
	// OpenAI
	"maximum context length",
	"reduce the length of the messages",
	// Mistral
	"tokens in the prompt exceeds",
	"use a shorter prompt",
	// Generic
	"context_length_exceeded",
	"context length exceeded",
	"context window exceeded",
	"exceeds the context window",
	"input length exceeds",
	"exceeds the maximum number of tokens",
	"maximum number of tokens allowed",
	"input token count",
	"too many tokens",
	"request too large for model",
}

// valueField 从 map、结构体或 error 上按名字取字段（大小写不敏感），供多个工具复用。
func valueField(value any, names ...string) (any, bool) {
	if value == nil {
		return nil, false
	}
	switch m := value.(type) {
	case map[string]any:
		for _, name := range names {
			if v, ok := m[name]; ok {
				return v, true
			}
		}
	case map[string]string:
		for _, name := range names {
			if v, ok := m[name]; ok {
				return v, true
			}
		}
	}
	if err, ok := value.(error); ok {
		for _, name := range names {
			if strings.EqualFold(name, "message") {
				return err.Error(), true
			}
		}
	}
	rv := reflect.ValueOf(value)
	for rv.Kind() == reflect.Ptr || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil, false
		}
		rv = rv.Elem()
	}
	if rv.Kind() == reflect.Struct {
		t := rv.Type()
		for _, name := range names {
			for i := 0; i < t.NumField(); i++ {
				field := t.Field(i)
				if field.IsExported() && strings.EqualFold(field.Name, name) {
					return rv.Field(i).Interface(), true
				}
			}
		}
	}
	return nil, false
}

func stringField(value any, names ...string) string {
	field, ok := valueField(value, names...)
	if !ok {
		return ""
	}
	if s, ok := field.(string); ok {
		return s
	}
	return ""
}

func intField(value any, names ...string) (int, bool) {
	field, ok := valueField(value, names...)
	if !ok {
		return 0, false
	}
	switch v := field.(type) {
	case int:
		return v, true
	case int32:
		return int(v), true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	case json.Number:
		if parsed, err := v.Int64(); err == nil {
			return int(parsed), true
		}
	case string:
		if parsed, err := strconv.Atoi(v); err == nil {
			return parsed, true
		}
	}
	return 0, false
}

func arrayOfStrings(value any) ([]string, bool) {
	switch list := value.(type) {
	case []string:
		return list, true
	case []any:
		out := make([]string, 0, len(list))
		for _, item := range list {
			if s, ok := item.(string); ok {
				out = append(out, s)
			} else {
				out = append(out, stringifyValue(item))
			}
		}
		return out, true
	}
	return nil, false
}

func stringifyValue(value any) string {
	switch v := value.(type) {
	case nil:
		return "null"
	case string:
		return v
	case error:
		return v.Error()
	case bool:
		if v {
			return "true"
		}
		return "false"
	case float64:
		if v == math.Trunc(v) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return fmt.Sprint(v)
	}
}

func messageOf(err any) string {
	if err == nil {
		return ""
	}
	if e, ok := err.(error); ok {
		return e.Error()
	}
	if s, ok := err.(string); ok {
		return s
	}
	message, _ := valueField(err, "message")
	if s, ok := message.(string); ok {
		return s
	}
	return ""
}

// IsContextLengthError 判断错误是否表示请求超出模型上下文。
// provider 的负载可能是 error、普通 map 或字符串，三种形状都读；
// 反引号直接去掉而不是围着它匹配。
func IsContextLengthError(err any) bool {
	// 结构化 code 优先：有些 provider 只在 code 里说明该故障。
	code := strings.ToLower(stringField(err, "code"))
	if code == "" {
		if nested, ok := valueField(err, "error"); ok {
			code = strings.ToLower(stringField(nested, "code"))
		}
	}
	if strings.Contains(code, "context_length") ||
		strings.Contains(code, "context_window") ||
		(code == "invalid_argument" && strings.Contains(strings.ToLower(messageOf(err)), "token")) {
		return true
	}

	message := strings.ToLower(strings.ReplaceAll(messageOf(err), "`", ""))
	if message == "" {
		return false
	}
	if strings.Contains(message, "invalid_request_error") && strings.Contains(message, "context") {
		return true
	}
	for _, pattern := range contextLengthPatterns {
		if strings.Contains(message, pattern) {
			return true
		}
	}
	return false
}
