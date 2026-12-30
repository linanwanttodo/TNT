// 统一设置的层发现、别名归一化与合并语义。
//
// 来源：core/settings/merge.ts
package settings

import (
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"
)

// SettingsLayerKind 标识六个配置层。
type SettingsLayerKind string

const (
	LayerClaudeUser    SettingsLayerKind = "claudeUser"
	LayerUser          SettingsLayerKind = "user"
	LayerClaudeProject SettingsLayerKind = "claudeProject"
	LayerProject       SettingsLayerKind = "project"
	LayerClaudeLocal   SettingsLayerKind = "claudeLocal"
	LayerLocal         SettingsLayerKind = "local"
)

// SettingsLayerDescriptor 描述一个配置层文件。
type SettingsLayerDescriptor struct {
	Kind     SettingsLayerKind `json:"kind"`
	Path     string            `json:"path"`
	Scope    SettingsScope     `json:"scope"`
	Readonly bool              `json:"readonly"`
}

func joinPathWithSep(sep string, parts ...string) string {
	cleaned := make([]string, 0, len(parts))
	for i, part := range parts {
		if len(part) == 0 {
			continue
		}
		if i == 0 {
			part = strings.TrimRight(part, `/\`)
		} else {
			part = strings.TrimLeft(part, `/\`)
			part = strings.TrimRight(part, `/\`)
		}
		cleaned = append(cleaned, part)
	}
	return strings.Join(cleaned, sep)
}

// SettingsLayerDescriptorsOptions 是层发现参数；Sep 为空时用 "/"。
type SettingsLayerDescriptorsOptions struct {
	HomeDir   string
	GlobalDir string
	Cwd       string
	Sep       string
}

// SettingsLayerDescriptors 返回六个层，优先级从低到高；兼容层只读。
func SettingsLayerDescriptors(opts SettingsLayerDescriptorsOptions) []SettingsLayerDescriptor {
	sep := opts.Sep
	if sep == "" {
		sep = "/"
	}
	return []SettingsLayerDescriptor{
		{Kind: LayerClaudeUser, Path: joinPathWithSep(sep, opts.HomeDir, ".claude", "settings.json"), Scope: ScopeUser, Readonly: true},
		{Kind: LayerUser, Path: joinPathWithSep(sep, opts.GlobalDir, "settings.json"), Scope: ScopeUser, Readonly: false},
		{Kind: LayerClaudeProject, Path: joinPathWithSep(sep, opts.Cwd, ".claude", "settings.json"), Scope: ScopeProject, Readonly: true},
		{Kind: LayerProject, Path: joinPathWithSep(sep, opts.Cwd, ".tnt", "settings.json"), Scope: ScopeProject, Readonly: false},
		{Kind: LayerClaudeLocal, Path: joinPathWithSep(sep, opts.Cwd, ".claude", "settings.local.json"), Scope: ScopeLocal, Readonly: true},
		{Kind: LayerLocal, Path: joinPathWithSep(sep, opts.Cwd, ".tnt", "settings.local.json"), Scope: ScopeLocal, Readonly: false},
	}
}

// NormalizeLanguage 把 zh* 归一为 zh-CN、en* 归一为 en，其余原样返回。
func NormalizeLanguage(value string) string {
	lower := strings.ToLower(value)
	if lower == "zh" || strings.HasPrefix(lower, "zh-") || strings.HasPrefix(lower, "zh_") {
		return "zh-CN"
	}
	if lower == "en" || strings.HasPrefix(lower, "en-") || strings.HasPrefix(lower, "en_") {
		return "en"
	}
	return value
}

// NormalizeSettingsLayer 归一化未校验的一层原始数据中的旧别名。
func NormalizeSettingsLayer(raw any) map[string]any {
	record, ok := asRecord(raw)
	if !ok {
		return map[string]any{}
	}
	settings := cloneMap(record)

	languageRaw := ""
	hasLanguage := false
	if language, ok := settings["language"].(string); ok {
		languageRaw = language
		hasLanguage = true
	} else if locale, ok := settings["locale"].(string); ok {
		languageRaw = locale
		hasLanguage = true
	}
	if hasLanguage {
		language := NormalizeLanguage(languageRaw)
		settings["language"] = language
		settings["locale"] = language
	}

	permissions, hasPermissions := asRecord(settings["permissions"])
	var permissionsCopy map[string]any
	if hasPermissions {
		permissionsCopy = cloneMap(permissions)
	}
	defaultModeString := ""
	if mode, ok := settings["defaultMode"].(string); ok {
		defaultModeString = mode
	}
	if permissionsCopy != nil && permissionsCopy["defaultMode"] == nil && defaultModeString != "" {
		permissionsCopy["defaultMode"] = defaultModeString
	}
	if permissionsCopy == nil && defaultModeString != "" {
		settings["permissions"] = map[string]any{"defaultMode": defaultModeString}
	} else if permissionsCopy != nil {
		settings["permissions"] = permissionsCopy
	}
	if effective, ok := asRecord(settings["permissions"]); ok {
		if mode, ok := effective["defaultMode"].(string); ok {
			settings["defaultMode"] = mode
		}
	}

	if list, ok := settings["enabledPlugins"].([]any); ok {
		converted := map[string]any{}
		for _, entry := range list {
			if name, ok := entry.(string); ok {
				converted[name] = true
			}
		}
		settings["enabledPlugins"] = converted
	} else if list, ok := settings["enabledPlugins"].([]string); ok {
		converted := map[string]any{}
		for _, name := range list {
			converted[name] = true
		}
		settings["enabledPlugins"] = converted
	}

	if flat, exists := settings["team.autoConvoke"]; exists {
		delete(settings, "team.autoConvoke")
		team := map[string]any{}
		if existing, ok := asRecord(settings["team"]); ok {
			team = cloneMap(existing)
		}
		if team["autoConvoke"] == nil {
			team["autoConvoke"] = flat
		}
		settings["team"] = team
	}

	return settings
}

var keyMergeFields = map[string]struct{}{
	"env": {}, "ui": {}, "autocomplete": {}, "indexing": {}, "telemetry": {},
	"memory": {}, "tools": {}, "commands": {}, "skills": {}, "subagents": {},
	"modelRoles": {}, "providers": {}, "enabledPlugins": {}, "enabledMcpServers": {},
	"team": {}, "context": {}, "advisor": {},
}

func unionStrings(lower, higher any) []string {
	out := []string{}
	seen := map[string]struct{}{}
	for _, list := range []any{lower, higher} {
		for _, entry := range anySlice(list) {
			if text, ok := entry.(string); ok {
				if _, exists := seen[text]; !exists {
					seen[text] = struct{}{}
					out = append(out, text)
				}
			}
		}
	}
	return out
}

// SettingsLayer 是合并时的一层已校验设置。
type SettingsLayer struct {
	Kind     SettingsLayerKind `json:"kind"`
	Settings map[string]any    `json:"settings"`
}

// MergeSettingsLayers 按优先级从低到高合并设置层。
func MergeSettingsLayers(layers []SettingsLayer) map[string]any {
	merged := map[string]any{}
	for _, layer := range layers {
		for key, value := range layer.Settings {
			if value == nil {
				continue
			}
			if key == "models" {
				if list, ok := anySliceOK(value); ok {
					existing := []any{}
					if prev, ok := anySliceOK(merged["models"]); ok {
						existing = append(existing, prev...)
					}
					for _, entry := range list {
						entryMap, ok := asRecord(entry)
						if !ok {
							continue
						}
						replaced := false
						for i := range existing {
							candidate, ok := asRecord(existing[i])
							if ok && candidate["name"] == entryMap["name"] {
								existing[i] = entryMap
								replaced = true
								break
							}
						}
						if !replaced {
							existing = append(existing, entryMap)
						}
					}
					merged["models"] = existing
					continue
				}
			}
			if key == "permissions" {
				if valueMap, ok := asRecord(value); ok {
					lower, _ := asRecord(merged["permissions"])
					next := map[string]any{}
					for k, v := range lower {
						next[k] = v
					}
					for k, v := range valueMap {
						next[k] = v
					}
					for _, listKey := range []string{"allow", "ask", "deny", "additionalDirectories"} {
						union := unionStrings(lower[listKey], valueMap[listKey])
						if len(union) > 0 {
							next[listKey] = stringSliceAny(union)
						} else {
							delete(next, listKey)
						}
					}
					merged["permissions"] = next
					continue
				}
			}
			if key == "hooks" {
				if valueMap, ok := asRecord(value); ok {
					lower, _ := asRecord(merged["hooks"])
					next := map[string]any{}
					for k, v := range lower {
						next[k] = v
					}
					for event, entries := range valueMap {
						prior := anySlice(lower[event])
						combined := append([]any{}, prior...)
						combined = append(combined, anySlice(entries)...)
						next[event] = combined
					}
					merged["hooks"] = next
					continue
				}
			}
			if _, isKeyMerge := keyMergeFields[key]; isKeyMerge {
				if valueMap, ok := asRecord(value); ok {
					lower, _ := asRecord(merged[key])
					next := map[string]any{}
					for k, v := range lower {
						next[k] = v
					}
					for k, v := range valueMap {
						next[k] = v
					}
					merged[key] = next
					continue
				}
			}
			merged[key] = value
		}
	}

	if language, ok := merged["language"].(string); ok {
		merged["locale"] = language
	}
	if permissions, ok := asRecord(merged["permissions"]); ok {
		if mode, ok := permissions["defaultMode"].(string); ok {
			merged["defaultMode"] = mode
		} else {
			merged["defaultMode"] = "auto"
		}
	} else {
		merged["defaultMode"] = "auto"
	}
	return merged
}

// SettingsSourceInfo 是某个 dot-path 最终胜出来源的说明。
type SettingsSourceInfo struct {
	Scope    SettingsScope     `json:"scope"`
	Kind     SettingsLayerKind `json:"kind"`
	Path     string            `json:"path"`
	Readonly bool              `json:"readonly"`
}

// SettingsSourceLayer 是来源计算输入的一层。
type SettingsSourceLayer struct {
	Descriptor SettingsLayerDescriptor
	Settings   map[string]any
}

// ComputeSettingsSources 返回每个 dot-path 的胜出来源层。
func ComputeSettingsSources(layers []SettingsSourceLayer) map[string]SettingsSourceInfo {
	sources := map[string]SettingsSourceInfo{}
	var walk func(value any, prefix string, source SettingsSourceInfo)
	walk = func(value any, prefix string, source SettingsSourceInfo) {
		if valueMap, ok := asRecord(value); ok && len(valueMap) > 0 {
			for key, child := range valueMap {
				if child != nil {
					walk(child, prefix+"."+key, source)
				}
			}
			return
		}
		sources[prefix] = source
	}
	for _, layer := range layers {
		source := SettingsSourceInfo{
			Scope:    layer.Descriptor.Scope,
			Kind:     layer.Descriptor.Kind,
			Path:     layer.Descriptor.Path,
			Readonly: layer.Descriptor.Readonly,
		}
		for key, value := range layer.Settings {
			if value != nil {
				walk(value, key, source)
			}
		}
	}
	return sources
}

// DiffSettingsKeys 返回两个设置对象 JSON 值不同的顶层 key（已排序）。
func DiffSettingsKeys(a, b map[string]any) []string {
	keys := map[string]struct{}{}
	for key := range a {
		keys[key] = struct{}{}
	}
	for key := range b {
		keys[key] = struct{}{}
	}
	changed := []string{}
	for key := range keys {
		if !jsonEqual(a[key], b[key]) {
			changed = append(changed, key)
		}
	}
	sort.Strings(changed)
	return changed
}

func jsonEqual(a, b any) bool {
	left, errA := json.Marshal(a)
	right, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(left) == string(right)
}

// settingsFilepathJoin 供服务测试计算相对路径用（保持与 filepath 一致的跨平台行为）。
func settingsFilepathJoin(parts ...string) string {
	return filepath.Join(parts...)
}
