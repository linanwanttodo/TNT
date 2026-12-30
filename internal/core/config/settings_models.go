// 把统一设置中的 models 合并进运行时配置（与编辑器共享同一套转换/优先级/密钥解析）。
// 设置模型按 name 覆盖配置文件的同名模型，新名字追加；任何坏条目只产生 warning。
//
// 来源：core/config/settingsModels.ts（合并逻辑来自 core/settings/settingsModels.ts）
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// SettingsModelWarning 是面向用户、不含密钥的问题说明。
type SettingsModelWarning struct {
	Kind    string `json:"kind"`
	Name    string `json:"name,omitempty"`
	Message string `json:"message"`
}

// SettingsModelsMergeResult 是合并结果。
type SettingsModelsMergeResult struct {
	Config             map[string]any
	Warnings           []string
	WarningDetails     []SettingsModelWarning
	DefaultModelName   string
	ModelRoles         map[string]string
	SettingsModelNames []string
}

// MergeSettingsModelsIntoConfig 把 settings.models 合并进未展开配置的 map。
func MergeSettingsModelsIntoConfig(config map[string]any, cwd string) (map[string]any, SettingsModelsMergeResult) {
	result := SettingsModelsMergeResult{Config: config}
	encoded, err := json.Marshal(config)
	if err != nil {
		return config, result
	}
	var base AssistantUnrolled
	if err := json.Unmarshal(encoded, &base); err != nil {
		return config, result
	}
	merged := settings.MergeSettingsModelsIntoConfig(base, settings.MergeSettingsModelsIntoConfigOptions{
		GlobalDir:        util.Env.ContinueHome(),
		Cwd:              cwd,
		IsProjectTrusted: func(candidate string) bool { return IsProjectTrusted(candidate) },
	})
	result.Warnings = merged.Warnings
	result.DefaultModelName = merged.DefaultModelName
	result.ModelRoles = merged.ModelRoles
	result.SettingsModelNames = merged.SettingsModelNames
	for _, warning := range merged.WarningDetails {
		result.WarningDetails = append(result.WarningDetails, SettingsModelWarning{
			Kind: warning.Kind, Name: warning.Name, Message: warning.Message,
		})
	}
	if len(merged.Config.Models) == 0 && len(base.Models) == 0 {
		return config, result
	}
	encodedModels, err := json.Marshal(merged.Config.Models)
	if err != nil {
		return config, result
	}
	var models []any
	if err := json.Unmarshal(encodedModels, &models); err != nil {
		return config, result
	}
	out := make(map[string]any, len(config)+1)
	for key, value := range config {
		out[key] = value
	}
	out["models"] = models
	result.Config = out
	return out, result
}

// MergeSettingsModels 是 settings_models.ts 的公开入口：先跑迁移/应用 settings env，
// 再合并模型并打印 warning。
func MergeSettingsModels(config map[string]any, cwd string) (map[string]any, error) {
	LoadSettings(cwd)
	merged, result := MergeSettingsModelsIntoConfig(config, cwd)
	for _, warning := range result.WarningDetails {
		util.Logger.Warn(warning.Message)
		switch warning.Kind {
		case "missingProviderModel":
			fmt.Fprintln(os.Stderr, i18nModelWarning("settings.modelMissingProviderModel", warning.Name))
		case "missingSecretApiKey":
			fmt.Fprintln(os.Stderr, i18nModelWarning("settings.modelSecretApiKey", warning.Name))
		}
	}
	return merged, nil
}

func i18nModelWarning(key, name string) string {
	return strings.TrimSpace(i18n.T(key, map[string]any{"name": name}))
}
