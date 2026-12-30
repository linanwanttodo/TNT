// 设置视图用的旧 config.yaml 模型聚合：settings 条目按 name 覆盖旧文件，
// 旧文件不在这里写回；用 mtime/ctime/size 做缓存。
//
// 来源：core/settings/legacyConfigModels.ts
package settings

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// LegacyConfigModels 是旧 config.yaml 中与设置视图相关的字段。
type LegacyConfigModels struct {
	Models    []map[string]any `json:"models,omitempty"`
	Model     string           `json:"model,omitempty"`
	Providers map[string]any   `json:"providers,omitempty"`
}

type configStat struct {
	mtimeMs int64
	ctimeMs int64
	size    int64
}

type legacyCacheEntry struct {
	stat  configStat
	value LegacyConfigModels
}

var legacyModelCache = struct {
	mu      sync.Mutex
	entries map[string]legacyCacheEntry
}{entries: map[string]legacyCacheEntry{}}

func sameConfigStat(a, b configStat) bool {
	return a.mtimeMs == b.mtimeMs && a.ctimeMs == b.ctimeMs && a.size == b.size
}

// ReadLegacyConfigModels 读取 <globalDir>/config.yaml 的模型/默认模型/provider。
func ReadLegacyConfigModels(globalDir string) LegacyConfigModels {
	file := filepath.Join(globalDir, "config.yaml")
	info, err := os.Stat(file)
	if err != nil {
		return LegacyConfigModels{}
	}
	stamp := configStat{
		mtimeMs: info.ModTime().UnixMilli(),
		size:    info.Size(),
	}
	legacyModelCache.mu.Lock()
	cached, hasCached := legacyModelCache.entries[file]
	legacyModelCache.mu.Unlock()
	if hasCached && sameConfigStat(cached.stat, stamp) {
		return cached.value
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return LegacyConfigModels{}
	}
	var parsed any
	if err := yaml.Unmarshal(data, &parsed); err != nil {
		return LegacyConfigModels{}
	}
	record, _ := asRecord(parsed)
	value := LegacyConfigModels{}
	if list, ok := anySliceOK(record["models"]); ok {
		models := []map[string]any{}
		for _, entry := range list {
			entryMap, ok := asRecord(entry)
			if !ok {
				continue
			}
			if _, ok := entryMap["name"].(string); ok {
				models = append(models, entryMap)
			}
		}
		value.Models = models
	}
	if model, ok := record["model"].(string); ok && strings.TrimSpace(model) != "" {
		value.Model = strings.TrimSpace(model)
	}
	if providers, ok := asRecord(record["providers"]); ok {
		value.Providers = providers
	}
	legacyModelCache.mu.Lock()
	legacyModelCache.entries[file] = legacyCacheEntry{stat: stamp, value: value}
	legacyModelCache.mu.Unlock()
	return value
}

// MergeLegacyConfigModels 把旧 config.yaml 模型合入设置（设置条目优先，结果按 name 排序）。
func MergeLegacyConfigModels(settings map[string]any, globalDir string) map[string]any {
	legacy := ReadLegacyConfigModels(globalDir)
	merged := cloneMap(settings)
	if len(legacy.Models) > 0 {
		byName := map[string]map[string]any{}
		for _, model := range legacy.Models {
			byName[strings.TrimSpace(toString(model["name"]))] = model
		}
		if existing, ok := anySliceOK(merged["models"]); ok {
			for _, model := range existing {
				modelMap, ok := asRecord(model)
				if !ok {
					continue
				}
				if name, ok := modelMap["name"].(string); ok {
					byName[name] = modelMap
				}
			}
		}
		names := make([]string, 0, len(byName))
		for name := range byName {
			names = append(names, name)
		}
		sort.Strings(names)
		list := make([]any, 0, len(names))
		for _, name := range names {
			list = append(list, byName[name])
		}
		merged["models"] = list
	}
	if merged["model"] == nil && legacy.Model != "" {
		merged["model"] = legacy.Model
	}
	if merged["providers"] == nil && legacy.Providers != nil {
		merged["providers"] = legacy.Providers
	}
	return merged
}

func toString(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}
