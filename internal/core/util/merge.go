// JSON 配置合并：把 second 合并进 first 的深拷贝，支持数组按 key 覆盖。
//
// 来源：core/util/merge.ts
package util

import "github.com/linanwanttodo/TNT/internal/core"

// MergeJSON 合并两个 JSON 对象，返回新对象而不修改入参。
// mergeBehavior 为 "overwrite" 时 second 的每个键直接覆盖；
// mergeKeys 可针对某个数组键提供“是否视为同一条目”的判断，命中时保留 first 中未命中的条目，
// 并以 second 的条目替换命中项。
func MergeJSON(
	first, second map[string]any,
	mergeBehavior core.ConfigMergeType,
	mergeKeys map[string]func(a, b any) bool,
) map[string]any {
	copyOfFirst := deepCopyJSONObject(first)

	for key, secondValue := range second {
		firstValue, exists := copyOfFirst[key]
		if !exists || mergeBehavior == "overwrite" {
			copyOfFirst[key] = secondValue
			continue
		}

		secondArray, secondIsArray := secondValue.([]any)
		firstArray, firstIsArray := firstValue.([]any)
		if secondIsArray && firstIsArray {
			if mergeKey := mergeKeyFunc(mergeKeys, key); mergeKey != nil {
				keptFromFirst := make([]any, 0, len(firstArray))
				for _, item := range firstArray {
					overridden := false
					for _, item2 := range secondArray {
						if mergeKey(item, item2) {
							overridden = true
							break
						}
					}
					if !overridden {
						keptFromFirst = append(keptFromFirst, item)
					}
				}
				copyOfFirst[key] = append(keptFromFirst, secondArray...)
			} else {
				merged := make([]any, 0, len(firstArray)+len(secondArray))
				merged = append(merged, firstArray...)
				merged = append(merged, secondArray...)
				copyOfFirst[key] = merged
			}
			continue
		}

		firstObj, firstIsObj := firstValue.(map[string]any)
		secondObj, secondIsObj := secondValue.(map[string]any)
		if firstIsObj && secondIsObj {
			copyOfFirst[key] = MergeJSON(firstObj, secondObj, mergeBehavior, nil)
			continue
		}

		copyOfFirst[key] = secondValue
	}

	return copyOfFirst
}

// mergeKeyFunc 读取某个键对应的数组判重函数，避免 nil map 访问。
func mergeKeyFunc(mergeKeys map[string]func(a, b any) bool, key string) func(a, b any) bool {
	if mergeKeys == nil {
		return nil
	}
	return mergeKeys[key]
}

// deepCopyJSONObject 递归复制 map/slice；不可序列化值（如函数）原样保留，
// 与 TS 的 JSON 往返相比还能保住整数等 Go 原生类型。
func deepCopyJSONObject(src map[string]any) map[string]any {
	if src == nil {
		return map[string]any{}
	}
	copied := make(map[string]any, len(src))
	for k, v := range src {
		copied[k] = deepCopyJSONValue(v)
	}
	return copied
}

func deepCopyJSONValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return deepCopyJSONObject(typed)
	case []any:
		copied := make([]any, len(typed))
		for i, item := range typed {
			copied[i] = deepCopyJSONValue(item)
		}
		return copied
	default:
		return value
	}
}
