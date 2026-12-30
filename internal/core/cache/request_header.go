// 请求头形状比较：判断缓存前缀是否仍然适用时，直接比较规范化形态，
// 从而能说出是哪个字段发生了变化，而不只是"变了"。
//
// 来源：core/cache/requestHeader.ts
package cache

import (
	"encoding/json"
	"reflect"
	"sort"
)

// RequestHeader 是决定缓存前缀是否适用的请求头字段。
type RequestHeader struct {
	Model                string   `json:"model"`
	SystemMessage        *string  `json:"systemMessage,omitempty"`
	SystemMessageUpdates []string `json:"systemMessageUpdates,omitempty"`
	Tools                []any    `json:"tools,omitempty"`
	Temperature          *float64 `json:"temperature,omitempty"`
	MaxTokens            *int     `json:"maxTokens,omitempty"`
	Mode                 *string  `json:"mode,omitempty"`
}

// CanonicalRequestHeader 与 RequestHeader 相同，但把空工具列表规范化为字段缺失。
type CanonicalRequestHeader = RequestHeader

// CanonicalHeader 返回规范化后的请求头：空工具列表与空更新列表视为缺失；
// mode 不属于缓存前缀，规范化时丢弃。
func CanonicalHeader(header RequestHeader) CanonicalRequestHeader {
	canonical := RequestHeader{
		Model:         header.Model,
		SystemMessage: header.SystemMessage,
		Temperature:   header.Temperature,
		MaxTokens:     header.MaxTokens,
	}
	if len(header.SystemMessageUpdates) > 0 {
		canonical.SystemMessageUpdates = header.SystemMessageUpdates
	}
	if len(header.Tools) > 0 {
		canonical.Tools = header.Tools
	}
	return canonical
}

// valuesEqual 把两个值各自转成 JSON 再解码后做深比较：
// 与 JS 的 JSON.stringify 比较一致，同时不受 map 键顺序影响。
func valuesEqual(a, b any) bool {
	norm := func(v any) any {
		if v == nil {
			return nil
		}
		encoded, err := json.Marshal(v)
		if err != nil {
			return v
		}
		var decoded any
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			return v
		}
		return decoded
	}
	return reflect.DeepEqual(norm(a), norm(b))
}

func headerFieldValue(header CanonicalRequestHeader, field string) any {
	switch field {
	case "model":
		return header.Model
	case "systemMessage":
		if header.SystemMessage == nil {
			return nil
		}
		return *header.SystemMessage
	case "systemMessageUpdates":
		if len(header.SystemMessageUpdates) == 0 {
			return nil
		}
		return header.SystemMessageUpdates
	case "tools":
		if len(header.Tools) == 0 {
			return nil
		}
		return header.Tools
	case "temperature":
		if header.Temperature == nil {
			return nil
		}
		return *header.Temperature
	case "maxTokens":
		if header.MaxTokens == nil {
			return nil
		}
		return *header.MaxTokens
	}
	return nil
}

// HeaderEqualsResult 是 HeaderEquals 的返回值，字段名用于日志指出差异处。
type HeaderEqualsResult struct {
	Equal           bool
	DifferingFields []string
}

// HeaderEquals 逐字段比较两个请求头（工具按有序序列比较）。
func HeaderEquals(a, b RequestHeader) HeaderEqualsResult {
	ca := CanonicalHeader(a)
	cb := CanonicalHeader(b)
	fields := []string{
		"model",
		"systemMessage",
		"systemMessageUpdates",
		"tools",
		"temperature",
		"maxTokens",
	}
	differing := []string{}
	for _, field := range fields {
		if !valuesEqual(headerFieldValue(ca, field), headerFieldValue(cb, field)) {
			differing = append(differing, field)
		}
	}
	return HeaderEqualsResult{Equal: len(differing) == 0, DifferingFields: differing}
}

// FoldRequestHeaderResult 是 FoldRequestHeader 的返回值。
type FoldRequestHeaderResult struct {
	Key    string
	Fields []string
}

type canonicalField struct {
	key   string
	value any
}

// FoldRequestHeader 从定义本身指出请求的哪些部分变了：返回排序后的字段名与规范 JSON。
func FoldRequestHeader(header RequestHeader) FoldRequestHeaderResult {
	canonical := CanonicalHeader(header)
	entries := []canonicalField{{"model", canonical.Model}}
	if canonical.MaxTokens != nil {
		entries = append(entries, canonicalField{"maxTokens", *canonical.MaxTokens})
	}
	if canonical.SystemMessage != nil {
		entries = append(entries, canonicalField{"systemMessage", *canonical.SystemMessage})
	}
	if len(canonical.SystemMessageUpdates) > 0 {
		entries = append(entries, canonicalField{"systemMessageUpdates", canonical.SystemMessageUpdates})
	}
	if canonical.Temperature != nil {
		entries = append(entries, canonicalField{"temperature", *canonical.Temperature})
	}
	if len(canonical.Tools) > 0 {
		entries = append(entries, canonicalField{"tools", canonical.Tools})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].key < entries[j].key })

	fields := make([]string, len(entries))
	for i, entry := range entries {
		fields[i] = entry.key
	}
	// 按字段名排序后的键序序列化，与 TS 的 replacer 数组行为一致。
	key := "{"
	for i, entry := range entries {
		if i > 0 {
			key += ","
		}
		name, _ := json.Marshal(entry.key)
		value, _ := json.Marshal(entry.value)
		key += string(name) + ":" + string(value)
	}
	key += "}"
	return FoldRequestHeaderResult{Key: key, Fields: fields}
}
