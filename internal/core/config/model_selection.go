// 所选模型（settings.json 的 `model`）的读取与写入。
//
// CLI 与 GUI 共享同一个设置；config.yaml 里旧的 `model:` 键作为兼容窗口的
// 双读回退，默认配置不再写入它；显式 --config 指定的文件仍在自身保存选择。
//
// 来源：core/config/modelSelection.ts
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DefaultConfigPath 返回默认 config.yaml 路径。
func DefaultConfigPath() string {
	return filepath.Join(util.Env.ContinueHome(), "config.yaml")
}

func isDefaultConfig(file string) bool {
	abs, err := filepath.Abs(file)
	defaultAbs, err2 := filepath.Abs(DefaultConfigPath())
	if err != nil || err2 != nil {
		return filepath.Clean(file) == filepath.Clean(DefaultConfigPath())
	}
	return abs == defaultAbs
}

func readYamlModelName(file string) *string {
	if _, err := os.Stat(file); err != nil {
		return nil
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var parsed any
	if err := yaml.Unmarshal(raw, &parsed); err != nil {
		util.Logger.Warn("Failed to read the selected model", map[string]any{"error": err.Error(), "path": file})
		return nil
	}
	obj, ok := parsed.(map[string]any)
	if !ok {
		return nil
	}
	selected, ok := obj["model"].(string)
	if !ok {
		return nil
	}
	trimmed := strings.TrimSpace(selected)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// ReadSelectedModelName 读取当前所选模型名；未设置返回 nil。
func ReadSelectedModelName(fileArg ...string) *string {
	file := DefaultConfigPath()
	if len(fileArg) > 0 && fileArg[0] != "" {
		file = fileArg[0]
	}
	if !isDefaultConfig(file) {
		return readYamlModelName(file)
	}
	// ~/.claude/settings.json 里的 model 是 Claude Code 的模型名（group/one 之类），
	// 不是 TNT 的模型名，不能当作已选模型。
	merged, sources, _ := LoadSettingsWithSources("")
	if model, ok := merged["model"].(string); ok && strings.TrimSpace(model) != "" && !isClaudeSettingsSource(sources["model"]) {
		return &model
	}
	return readYamlModelName(file)
}

func isClaudeSettingsSource(source map[string]any) bool {
	kind, _ := source["kind"].(string)
	return kind == string(settings.LayerClaudeUser) ||
		kind == string(settings.LayerClaudeProject) ||
		kind == string(settings.LayerClaudeLocal)
}

func declaredYamlModels(file string) []string {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var doc struct {
		Models []map[string]any `yaml:"models"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	var names []string
	for _, entry := range doc.Models {
		if name, ok := entry["name"].(string); ok {
			names = append(names, name)
		}
	}
	return names
}

// WriteSelectedModelName 写入所选模型名；默认配置只写 settings.json，
// 显式配置文件写回该 YAML 文件。
// BuiltinModelNamesProvider 由宿主注入内置模型名（如 OpenCode 免费模型），
// 让 /model 选择内置模型后也能写进设置并跨重启记住。
var BuiltinModelNamesProvider func() []string

func WriteSelectedModelName(modelName string, fileArg ...string) error {
	file := DefaultConfigPath()
	if len(fileArg) > 0 && fileArg[0] != "" {
		file = fileArg[0]
	}
	if !isDefaultConfig(file) {
		return writeYamlSelectedModelName(modelName, file)
	}

	settings := LoadSettings("")
	declared := map[string]struct{}{}
	if models, ok := settings["models"].([]any); ok {
		for _, entry := range models {
			if m, ok := entry.(map[string]any); ok {
				if name, ok := m["name"].(string); ok && name != "" {
					declared[name] = struct{}{}
				}
			}
		}
	}
	for _, name := range declaredYamlModels(file) {
		declared[name] = struct{}{}
	}
	if BuiltinModelNamesProvider != nil {
		for _, name := range BuiltinModelNamesProvider() {
			declared[name] = struct{}{}
		}
	}
	if len(declared) > 0 {
		if _, ok := declared[modelName]; !ok {
			return fmt.Errorf("%s", i18n.T("config.selectedModelUnknown", map[string]any{
				"model": modelName,
				"path":  file,
			}))
		}
	}

	// 只写 settings；config.yaml 保留为只读回退。
	if err := WriteSettingValue("model", modelName, "user", ""); err != nil {
		return err
	}
	return nil
}

func writeYamlSelectedModelName(modelName, file string) error {
	if _, err := os.Stat(file); err != nil {
		return fmt.Errorf("%s", i18n.T("config.selectedModelFileMissing", map[string]any{"path": file}))
	}
	declared := declaredYamlModels(file)
	found := false
	for _, name := range declared {
		if name == modelName {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("%s", i18n.T("config.selectedModelUnknown", map[string]any{
			"model": modelName,
			"path":  file,
		}))
	}

	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var node yaml.Node
	if err := yaml.Unmarshal(raw, &node); err != nil {
		return err
	}
	if node.Kind == yaml.DocumentNode && len(node.Content) > 0 {
		root := node.Content[0]
		if root.Kind == yaml.MappingNode {
			setYamlMappingKey(root, "model", modelName)
		}
	}
	encoded, err := yaml.Marshal(&node)
	if err != nil {
		return err
	}
	if err := util.WriteFileAtomically(file, string(encoded)); err != nil {
		return err
	}
	SetConfigFilePermissions(file)
	return nil
}

// setYamlMappingKey 在保留原有键值对与注释的前提下设置（或追加）一个字符串键。
func setYamlMappingKey(mapping *yaml.Node, key, value string) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content[i+1].Kind = yaml.ScalarNode
			mapping.Content[i+1].Tag = "!!str"
			mapping.Content[i+1].Value = value
			return
		}
	}
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value},
	)
}
