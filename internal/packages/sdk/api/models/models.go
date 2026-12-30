// 文件说明：models 包桶文件（TS 的 index.ts 为纯 re-export），同时集中放置
// OpenAPI 生成模型共用的字段读取辅助函数。
// 来源：packages/sdk/typescript/api/src/models/index.ts
package models

// asMap 把 JSON 解析结果转成对象 map；非对象（含 null）返回 nil。
func asMap(data any) map[string]any {
	m, _ := data.(map[string]any)
	return m
}

// getString 读取 JSON 对象的字符串字段；缺失或类型不符返回空串。
func getString(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

// getStringPtr 读取可空字符串字段；缺失或 null 返回 nil。
func getStringPtr(m map[string]any, key string) *string {
	v, ok := m[key]
	if !ok || v == nil {
		return nil
	}
	if s, ok := v.(string); ok {
		return &s
	}
	return nil
}

// getBoolPtr 读取可空布尔字段；缺失或 null 返回 nil。
func getBoolPtr(m map[string]any, key string) *bool {
	v, ok := m[key]
	if !ok || v == nil {
		return nil
	}
	if b, ok := v.(bool); ok {
		return &b
	}
	return nil
}

// getStringSlice 读取可空字符串数组字段；缺失或 null 返回 nil。
func getStringSlice(m map[string]any, key string) []string {
	v, ok := m[key]
	if !ok || v == nil {
		return nil
	}
	switch s := v.(type) {
	case []string:
		return s
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			if str, ok := item.(string); ok {
				out = append(out, str)
			}
		}
		return out
	}
	return nil
}

// hasKey 判断对象是否包含某 key（对应 TS 的 "key" in value）。
func hasKey(m map[string]any, key string) bool {
	_, ok := m[key]
	return ok
}
