// CLI 同步读取设置文件的辅助：层文件路径、信任过滤后的生效文件、
// 单 key 写入/删除与逐 key 的标量/数组/布尔读取。
//
// 来源：core/settings/settingsFiles.ts
package settings

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

var warnedUntrustedProject bool

// pluginSettingsBaseHook 允许插件层提供最低优先级默认值。
// shortcut: core/plugins/pluginSettings.ts（batch 16）尚未落盘，先保留注入点。
var pluginSettingsBaseHook func() map[string]any

// SetPluginSettingsBaseHook 注入插件设置默认值来源。
func SetPluginSettingsBaseHook(hook func() map[string]any) {
	pluginSettingsBaseHook = hook
}

func defaultHomeDir(homeDir string) string {
	if homeDir != "" {
		return homeDir
	}
	home, _ := os.UserHomeDir()
	return home
}

func defaultCwd(cwd string) string {
	if cwd != "" {
		return cwd
	}
	cwd, _ = os.Getwd()
	return cwd
}

// GetSettingsFilePaths 返回六个设置文件路径，优先级从低到高。
func GetSettingsFilePaths(cwd, homeDir string) []string {
	cwd = defaultCwd(cwd)
	home := defaultHomeDir(homeDir)
	descriptors := SettingsLayerDescriptors(SettingsLayerDescriptorsOptions{
		HomeDir:   home,
		GlobalDir: util.GlobalDir(home),
		Cwd:       cwd,
		Sep:       string(filepath.Separator),
	})
	paths := make([]string, 0, len(descriptors))
	for _, layer := range descriptors {
		paths = append(paths, layer.Path)
	}
	return paths
}

// GetEffectiveSettingsFilePaths 返回当前可生效的设置文件；未信任项目只保留 user 层。
func GetEffectiveSettingsFilePaths(cwd, homeDir string) []string {
	cwd = defaultCwd(cwd)
	paths := GetSettingsFilePaths(cwd, homeDir)
	trustable := ProjectConfigFiles(cwd)
	home := defaultHomeDir(homeDir)
	if len(trustable) == 0 || IsProjectTrusted(cwd, util.GlobalDir(home)) {
		return paths
	}
	if !warnedUntrustedProject {
		warnedUntrustedProject = true
		fmt.Fprintln(os.Stderr, i18n.T("settings.untrustedProject", map[string]any{"path": cwd}))
	}
	userOnly := map[string]struct{}{
		filepath.Join(home, ".claude", "settings.json"):      {},
		filepath.Join(util.GlobalDir(home), "settings.json"): {},
	}
	out := []string{}
	for _, filePath := range paths {
		if _, ok := userOnly[filePath]; ok {
			out = append(out, filePath)
		}
	}
	return out
}

// ReadSettingsFile 读取一个设置文件（丢失或非法返回 nil）。
func ReadSettingsFile(filePath string) map[string]any {
	return ReadSettingsFileSafe(filePath)
}

// GetProjectSettingsPath 返回项目可提交的设置文件路径。
func GetProjectSettingsPath(cwd string) string {
	return filepath.Join(defaultCwd(cwd), ".tnt", "settings.json")
}

// GetUserSettingsPath 返回用户全局设置文件路径。
func GetUserSettingsPath(homeDir string) string {
	return filepath.Join(util.GlobalDir(homeDir), "settings.json")
}

// WriteSettingsValue 把一个 key 写入设置文件，保留其他 key。
func WriteSettingsValue(filePath, key string, value any) error {
	return WriteSettingsFileValue(filePath, key, value, nil)
}

// DeleteSettingsValue 从设置文件删除一个 key，返回它是否存在。
func DeleteSettingsValue(filePath, key string) bool {
	existing := ReadSettingsFile(filePath)
	if existing == nil {
		return false
	}
	if _, ok := existing[key]; !ok {
		return false
	}
	next := cloneMap(existing)
	delete(next, key)
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return false
	}
	if err := util.WriteFileAtomically(filePath, string(data)+"\n"); err != nil {
		return false
	}
	return true
}

func mergedSettings(cwd, homeDir string) map[string]any {
	home := defaultHomeDir(homeDir)
	descriptors := SettingsLayerDescriptors(SettingsLayerDescriptorsOptions{
		HomeDir:   home,
		GlobalDir: util.GlobalDir(home),
		Cwd:       cwd,
		Sep:       string(filepath.Separator),
	})
	effective := map[string]struct{}{}
	for _, filePath := range GetEffectiveSettingsFilePaths(cwd, homeDir) {
		effective[filePath] = struct{}{}
	}
	layers := []SettingsLayer{}
	for _, layer := range descriptors {
		if _, ok := effective[layer.Path]; !ok {
			continue
		}
		raw := ReadSettingsFileSafe(layer.Path)
		if raw == nil {
			continue
		}
		layers = append(layers, SettingsLayer{Kind: layer.Kind, Settings: NormalizeSettingsLayer(raw)})
	}
	merged := MergeSettingsLayers(layers)
	if pluginSettingsBaseHook != nil {
		if pluginBase := pluginSettingsBaseHook(); pluginBase != nil {
			for key, value := range pluginBase {
				if merged[key] == nil {
					merged[key] = value
				}
			}
		}
	}
	return merged
}

// ReadSettingsString 返回某个 key 在生效设置中最高优先级的非空字符串值。
func ReadSettingsString(key, cwd, homeDir string) (string, bool) {
	merged := mergedSettings(defaultCwd(cwd), homeDir)
	candidates := []any{}
	if key == "theme" {
		candidates = []any{SettingsValueAt(merged, "ui.theme"), merged["theme"]}
	} else if key == "language" || key == "locale" {
		candidates = []any{merged["language"], merged["locale"]}
	} else {
		candidates = []any{SettingsValueAt(merged, key)}
	}
	for _, candidate := range candidates {
		if text, ok := candidate.(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text), true
		}
	}
	return "", false
}

// ReadSettingsStringArrayOptions 是字符串数组读取选项。
type ReadSettingsStringArrayOptions struct {
	TrustedOnly bool
}

// ReadSettingsStringArray 返回生效设置中某 key 的字符串数组；后一层替换前一层。
func ReadSettingsStringArray(key, cwd, homeDir string, options *ReadSettingsStringArrayOptions) ([]string, bool) {
	var value []string
	hasValue := false
	paths := GetEffectiveSettingsFilePaths(cwd, homeDir)
	for _, filePath := range paths {
		settings := ReadSettingsFile(filePath)
		if settings == nil {
			continue
		}
		candidate, ok := settings[key]
		if !ok {
			continue
		}
		list, ok := anySliceOK(candidate)
		if !ok {
			continue
		}
		cleaned := []string{}
		for _, entry := range list {
			if text, ok := entry.(string); ok {
				trimmed := strings.TrimSpace(text)
				if trimmed != "" {
					cleaned = append(cleaned, trimmed)
				}
			}
		}
		value = cleaned
		hasValue = true
	}
	if !hasValue {
		return nil, false
	}
	return value, true
}

// ReadSettingsBoolean 返回某 key 的布尔值；只认 JSON true/false。
func ReadSettingsBoolean(key, cwd, homeDir string) (bool, bool) {
	candidate := SettingsValueAt(mergedSettings(defaultCwd(cwd), homeDir), key)
	flag, ok := candidate.(bool)
	return flag, ok
}
