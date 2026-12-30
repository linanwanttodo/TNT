// providers: 简写块的展开与折叠：一个 provider 块共享 URL/key/协议，展开后进入普通 models 列表。
//
// 来源：packages/config-yaml/src/load/providerBlocks.ts
package load

import "reflect"

// ProviderBlockModel 是 providers[].models 里的模型条目（字符串或映射）。
type ProviderBlockModel struct {
	Name  string `json:"name"           yaml:"name"`
	Model string `json:"model,omitempty" yaml:"model,omitempty"`
}

// ProviderBlock 是 providers: 简写块的结构。
type ProviderBlock struct {
	Name            string `json:"name,omitempty"            yaml:"name,omitempty"`
	Provider        string `json:"provider"                  yaml:"provider"`
	APIBase         string `json:"apiBase,omitempty"         yaml:"apiBase,omitempty"`
	APIKey          string `json:"apiKey,omitempty"          yaml:"apiKey,omitempty"`
	UseResponsesAPI bool   `json:"useResponsesApi,omitempty" yaml:"useResponsesApi,omitempty"`
	Models          []any  `json:"models"                    yaml:"models"`
}

// inheritedKeys 是 models 条目可从父 provider 继承的键。
var inheritedKeys = []string{"apiBase", "apiKey", "useResponsesApi"}

func isRecord(value any) bool {
	if value == nil {
		return false
	}
	if _, ok := value.(map[string]any); ok {
		return true
	}
	// yaml.v3 可能解码成 map[any]any 以外的具名 map 类型（字符串键）。
	switch reflect.TypeOf(value).Kind() {
	case reflect.Map:
		return reflect.TypeOf(value).Key().Kind() == reflect.String
	default:
		return false
	}
}

func asRecord(value any) (map[string]any, bool) {
	if m, ok := value.(map[string]any); ok {
		return m, true
	}
	rv := reflect.ValueOf(value)
	if !rv.IsValid() || rv.Kind() != reflect.Map || rv.Type().Key().Kind() != reflect.String {
		return nil, false
	}
	out := make(map[string]any, rv.Len())
	iter := rv.MapRange()
	for iter.Next() {
		out[iter.Key().String()] = iter.Value().Interface()
	}
	return out, true
}

func normalizeModel(value any) map[string]any {
	if s, ok := value.(string); ok {
		return map[string]any{"name": s, "model": s}
	}
	raw, _ := asRecord(value)
	model := make(map[string]any, len(raw)+1)
	for k, v := range raw {
		model[k] = v
	}
	if _, ok := model["model"]; !ok || model["model"] == nil {
		model["model"] = model["name"]
	}
	return model
}

// ExpandProviderBlocks 把 providers: 展开进 models: 并移除 providers 键。
func ExpandProviderBlocks(document map[string]any) map[string]any {
	blocks, ok := document["providers"].([]any)
	if !ok {
		return document
	}

	expanded := make([]any, 0)
	for _, rawValue := range blocks {
		raw, ok := asRecord(rawValue)
		if !ok {
			continue
		}
		models, ok := raw["models"].([]any)
		if !ok {
			continue
		}
		provider := "openai"
		if p, ok := raw["provider"].(string); ok {
			provider = p
		}
		for _, value := range models {
			if _, isString := value.(string); !isString && !isRecord(value) {
				continue
			}
			model := normalizeModel(value)
			for _, key := range inheritedKeys {
				if v, ok := model[key]; !ok || v == nil {
					if parentValue, exists := raw[key]; exists && parentValue != nil {
						model[key] = parentValue
					}
				}
			}
			entry := make(map[string]any, len(model)+1)
			entry["provider"] = provider
			for k, v := range model {
				entry[k] = v
			}
			expanded = append(expanded, entry)
		}
	}

	flat := make([]any, 0)
	if existing, ok := document["models"].([]any); ok {
		flat = existing
	}
	rest := make(map[string]any, len(document))
	for k, v := range document {
		if k == "providers" {
			continue
		}
		rest[k] = v
	}
	rest["models"] = append(expanded, flat...)
	return rest
}

// FoldProviderBlocks 把扁平的 models 列表折回 providers: 结构；
// 同 family（provider）共有的 apiBase/apiKey/useResponsesApi 提升到块上，仅写一次。
func FoldProviderBlocks(document map[string]any, models []map[string]any) map[string]any {
	original, ok := document["providers"].([]any)
	if !ok {
		out := make(map[string]any, len(document)+1)
		for k, v := range document {
			out[k] = v
		}
		modelValues := make([]any, len(models))
		for i, m := range models {
			modelValues[i] = m
		}
		out["models"] = modelValues
		return out
	}

	folded := make([]any, 0, len(original))
	consumed := make(map[int]bool, len(models))
	for _, rawValue := range original {
		raw, ok := asRecord(rawValue)
		if !ok {
			continue
		}
		family, ok := raw["provider"].(string)
		if !ok {
			continue
		}
		familyModels := make([]map[string]any, 0, len(models))
		for index, model := range models {
			if provider, _ := model["provider"].(string); provider == family && !consumed[index] {
				familyModels = append(familyModels, model)
			}
		}
		for index, model := range models {
			if provider, _ := model["provider"].(string); provider == family {
				consumed[index] = true
			}
		}

		block := make(map[string]any, len(raw))
		for k, v := range raw {
			block[k] = v
		}
		for _, key := range inheritedKeys {
			values := make([]any, 0, len(familyModels))
			for _, model := range familyModels {
				if v, exists := model[key]; exists && v != nil {
					values = append(values, v)
				}
			}
			shared := len(values) == len(familyModels) && len(values) > 0
			if shared {
				first := values[0]
				for _, v := range values[1:] {
					if !reflect.DeepEqual(v, first) {
						shared = false
						break
					}
				}
			}
			if shared {
				block[key] = values[0]
			} else {
				delete(block, key)
			}
		}

		foldedModels := make([]any, 0, len(familyModels))
		for _, model := range familyModels {
			entry := make(map[string]any, len(model))
			for k, v := range model {
				entry[k] = v
			}
			delete(entry, "provider")
			for _, key := range inheritedKeys {
				entryValue, exists := entry[key]
				blockValue, blockExists := block[key]
				if exists && blockExists && reflect.DeepEqual(entryValue, blockValue) {
					delete(entry, key)
				}
			}
			foldedModels = append(foldedModels, entry)
		}
		block["models"] = foldedModels
		folded = append(folded, block)
	}

	remaining := make([]any, 0)
	for index, model := range models {
		if !consumed[index] {
			remaining = append(remaining, model)
		}
	}
	out := make(map[string]any, len(document)+1)
	for k, v := range document {
		if k == "models" {
			continue
		}
		out[k] = v
	}
	out["providers"] = folded
	if len(remaining) > 0 {
		out["models"] = remaining
	}
	return out
}
