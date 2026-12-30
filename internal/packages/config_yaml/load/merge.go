// 配置合并：包合并、展开后的 assistant 合并（带块去重）、requestOptions 深度合并。
//
// 来源：packages/config-yaml/src/load/merge.ts
package load

import (
	"encoding/json"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

func listOf(container map[string]any, key string) []any {
	if list, ok := container[key].([]any); ok {
		return list
	}
	return nil
}

func cloneMap(source map[string]any) map[string]any {
	out := make(map[string]any, len(source))
	for k, v := range source {
		out[k] = v
	}
	return out
}

// MergePackages 合并两个 config.yaml：块列表直接拼接，env 以后者覆盖，requestOptions 合并。
func MergePackages(current schemas.ConfigYaml, incoming schemas.ConfigYaml) schemas.ConfigYaml {
	out := cloneMap(current)
	for _, key := range []string{"models", "context", "data", "mcpServers", "rules", "prompts", "docs"} {
		combined := make([]any, 0, len(listOf(current, key))+len(listOf(incoming, key)))
		combined = append(combined, listOf(current, key)...)
		combined = append(combined, listOf(incoming, key)...)
		out[key] = combined
	}

	env := map[string]any{}
	if currentEnv, ok := current["env"].(map[string]any); ok {
		for k, v := range currentEnv {
			env[k] = v
		}
	}
	if incomingEnv, ok := incoming["env"].(map[string]any); ok {
		for k, v := range incomingEnv {
			env[k] = v
		}
	}
	out["env"] = env

	if merged := mergeRequestOptionsMaps(asStringMap(current["requestOptions"]), asStringMap(incoming["requestOptions"])); merged != nil {
		out["requestOptions"] = merged
	} else {
		delete(out, "requestOptions")
	}
	return out
}

// MergeUnrolledAssistants 合并两个展开后的 assistant：
// incoming 优先，按块类型用 name/标识去重，nil 占位被丢弃，空列表不写回。
func MergeUnrolledAssistants(current schemas.AssistantUnrolled, incoming schemas.AssistantUnrolled) schemas.AssistantUnrolled {
	assistant := cloneMap(current)

	env := map[string]any{}
	if currentEnv, ok := current["env"].(map[string]any); ok {
		for k, v := range currentEnv {
			env[k] = v
		}
	}
	if incomingEnv, ok := incoming["env"].(map[string]any); ok {
		for k, v := range incomingEnv {
			env[k] = v
		}
	}
	assistant["env"] = env

	if merged := mergeRequestOptionsMaps(asStringMap(current["requestOptions"]), asStringMap(incoming["requestOptions"])); merged != nil {
		assistant["requestOptions"] = merged
	} else {
		delete(assistant, "requestOptions")
	}

	detector := NewBlockDuplicationDetector()
	for _, blockType := range BLOCK_TYPES {
		allOfType := make([]any, 0, len(listOf(incoming, string(blockType)))+len(listOf(current, string(blockType))))
		allOfType = append(allOfType, listOf(incoming, string(blockType))...)
		allOfType = append(allOfType, listOf(current, string(blockType))...)
		deduplicated := make([]any, 0, len(allOfType))
		for _, block := range allOfType {
			if block != nil && !detector.IsDuplicated(block, blockType) {
				deduplicated = append(deduplicated, block)
			}
		}
		if len(deduplicated) > 0 {
			assistant[string(blockType)] = deduplicated
		} else {
			delete(assistant, string(blockType))
		}
	}
	return assistant
}

// MergeConfigYamlRequestOptions 合并 base 与 global 两个请求选项：
// base 覆盖简单值，headers 按 key 合并（base 优先），两边都空时 headers 为 nil。
func MergeConfigYamlRequestOptions(base *schemas.RequestOptions, global *schemas.RequestOptions) *schemas.RequestOptions {
	if base == nil && global == nil {
		return nil
	}
	if base == nil {
		return global
	}
	if global == nil {
		return base
	}

	merged := &schemas.RequestOptions{}
	// 逐字段：base 有值用 base，否则沿用 global。
	pickFloat := func(b, g *float64) *float64 {
		if b != nil {
			return b
		}
		return g
	}
	pickBool := func(b, g *bool) *bool {
		if b != nil {
			return b
		}
		return g
	}
	pickString := func(b, g *string) *string {
		if b != nil {
			return b
		}
		return g
	}
	merged.Timeout = pickFloat(base.Timeout, global.Timeout)
	merged.VerifySsl = pickBool(base.VerifySsl, global.VerifySsl)
	if base.CABundlePath != nil {
		merged.CABundlePath = base.CABundlePath
	} else {
		merged.CABundlePath = global.CABundlePath
	}
	merged.Proxy = pickString(base.Proxy, global.Proxy)
	if base.ExtraBodyProperties != nil {
		merged.ExtraBodyProperties = base.ExtraBodyProperties
	} else {
		merged.ExtraBodyProperties = global.ExtraBodyProperties
	}
	if base.NoProxy != nil {
		merged.NoProxy = base.NoProxy
	} else {
		merged.NoProxy = global.NoProxy
	}
	if base.ClientCertificate != nil {
		merged.ClientCertificate = base.ClientCertificate
	} else {
		merged.ClientCertificate = global.ClientCertificate
	}

	headers := map[string]string{}
	for k, v := range global.Headers {
		headers[k] = v
	}
	for k, v := range base.Headers {
		headers[k] = v
	}
	if len(headers) > 0 {
		merged.Headers = headers
	}
	return merged
}

func asStringMap(value any) map[string]any {
	if m, ok := value.(map[string]any); ok {
		return m
	}
	return nil
}

// mergeRequestOptionsMaps 是 map 形态的 requestOptions 合并，与 TS 的对象展开语义一致：
// base 的键覆盖 global 的同名键；headers 合并后为空则不写回。
func mergeRequestOptionsMaps(base map[string]any, global map[string]any) map[string]any {
	if base == nil && global == nil {
		return nil
	}
	if base == nil {
		return global
	}
	if global == nil {
		return base
	}
	out := make(map[string]any, len(global)+len(base))
	for k, v := range global {
		out[k] = v
	}
	for k, v := range base {
		if k == "headers" {
			continue
		}
		out[k] = v
	}
	headers := map[string]any{}
	if globalHeaders := asStringMap(global["headers"]); globalHeaders != nil {
		for k, v := range globalHeaders {
			headers[k] = v
		}
	}
	if baseHeaders := asStringMap(base["headers"]); baseHeaders != nil {
		for k, v := range baseHeaders {
			headers[k] = v
		}
	}
	if len(headers) > 0 {
		out["headers"] = headers
	} else {
		delete(out, "headers")
	}
	return out
}

// requestOptionsToMap 把强类型 RequestOptions 转成 map 形态，保持 YAML 键名。
func requestOptionsToMap(options *schemas.RequestOptions) map[string]any {
	if options == nil {
		return nil
	}
	data, err := json.Marshal(options)
	if err != nil {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil
	}
	return out
}
