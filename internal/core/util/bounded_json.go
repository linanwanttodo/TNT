// 带字节数与嵌套深度上限的 JSON 解析，防止不可信输入撑爆内存或栈。
//
// 来源：core/util/boundedJson.ts
package util

import (
	"encoding/json"
	"fmt"
)

// JsonParseLimits 是解析上限；零值字段使用默认上限。
type JsonParseLimits struct {
	MaxBytes *int
	MaxDepth *int
}

const (
	// DefaultMaxJSONBytes 是默认输入字节上限（8MB）。
	DefaultMaxJSONBytes = 8 * 1024 * 1024
	// DefaultMaxJSONDepth 是默认嵌套深度上限。
	DefaultMaxJSONDepth = 64
)

// ParseJSONWithLimits 校验大小与嵌套深度后再解析 JSON。
func ParseJSONWithLimits[T any](input string, limits JsonParseLimits) (T, error) {
	var out T
	maxBytes := DefaultMaxJSONBytes
	if limits.MaxBytes != nil {
		maxBytes = *limits.MaxBytes
	}
	maxDepth := DefaultMaxJSONDepth
	if limits.MaxDepth != nil {
		maxDepth = *limits.MaxDepth
	}
	if bytes := len(input); bytes > maxBytes {
		return out, fmt.Errorf("JSON input is %d bytes, above the %d limit", bytes, maxBytes)
	}

	// 逐字符扫描括号嵌套，字符串内（含转义）不计深度。
	depth := 0
	inString := false
	escaped := false
	for _, ch := range input {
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
		switch ch {
		case '"':
			inString = true
		case '{', '[':
			depth++
			if depth > maxDepth {
				return out, fmt.Errorf("JSON nesting is deeper than the %d limit", maxDepth)
			}
		case '}', ']':
			depth--
		}
	}

	if err := json.Unmarshal([]byte(input), &out); err != nil {
		return out, err
	}
	return out, nil
}
