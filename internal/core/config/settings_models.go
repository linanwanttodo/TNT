// 把统一设置中的 models 合并进运行时配置（与编辑器共享同一套转换/优先级/密钥解析）。
// 设置模型按 name 覆盖配置文件的同名模型，新名字追加；任何坏条目只产生 warning。
//
// 来源：core/config/settingsModels.ts（合并逻辑来自 core/settings/settingsModels.ts）
package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// SETTINGS_MODEL_SOURCE_FILE 是转换后模型条目标记的来源文件。
const SETTINGS_MODEL_SOURCE_FILE = "settings.json"

var validModelRoles = map[string]struct{}{
	"chat": {}, "edit": {}, "apply": {}, "summarize": {}, "title": {},
	"classify": {}, "autocomplete": {}, "embed": {}, "rerank": {},
	"subagent": {}, "search": {}, "advisor": {}, "commitMessage": {},
}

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

func isSettingsRecord(value any) (map[string]any, bool) {
	object, ok := value.(map[string]any)
	return object, ok
}

func isSecretRef(value any) bool {
	object, ok := value.(map[string]any)
	if !ok {
		return false
	}
	_, ok = object["$secret"].(string)
	return ok
}

func convertCapabilities(value any) []string {
	if list, ok := value.([]any); ok {
		var out []string
		for _, item := range list {
			if name, ok := item.(string); ok {
				out = append(out, name)
			}
		}
		return out
	}
	if record, ok := value.(map[string]any); ok {
		var out []string
		for name, enabled := range record {
			if enabled == true {
				out = append(out, name)
			}
		}
		return out
	}
	return nil
}

func resolveSettingsAPIKey(entry map[string]any, providerEntry map[string]any) (string, bool, bool) {
	value, ok := entry["apiKey"]
	if !ok && providerEntry != nil {
		value, ok = providerEntry["apiKey"]
	}
	if !ok {
		return "", false, false
	}
	// 返回值：apiKey、是否解析到（false 表示有值但没解析出来）、是否 secret 引用。
	switch v := value.(type) {
	case string:
		if v == "" {
			return "", false, false
		}
		return v, true, false
	case map[string]any:
		if envName, ok := v["$env"].(string); ok {
			if resolved := os.Getenv(envName); resolved != "" {
				return resolved, true, false
			}
			return "", false, false
		}
		if _, ok := v["$secret"].(string); ok {
			// shortcut: 共享密钥库（AES-GCM 存储，属 03.3）尚未落盘，$secret 暂按未解析处理。
			return "", false, true
		}
	}
	return "", false, false
}

// MergeSettingsModelsIntoConfig 把 settings.models 合并进未展开配置的 map。
func MergeSettingsModelsIntoConfig(config map[string]any, cwd string) (map[string]any, SettingsModelsMergeResult) {
	result := SettingsModelsMergeResult{Config: config}
	settings := LoadSettings(cwd)
	if settings == nil {
		return config, result
	}

	if model, ok := settings["model"].(string); ok && model != "" {
		result.DefaultModelName = model
	}
	if rawRoles, ok := settings["modelRoles"].(map[string]any); ok {
		roles := map[string]string{}
		for role, rawName := range rawRoles {
			if name, ok := rawName.(string); ok && name != "" {
				roles[role] = name
			}
		}
		if len(roles) > 0 {
			result.ModelRoles = roles
		}
	}

	entries, _ := settings["models"].([]any)
	if len(entries) == 0 {
		return config, result
	}

	providers, _ := settings["providers"].(map[string]any)
	models, _ := config["models"].([]any)
	// 拷贝一份避免改写调用方切片。
	models = append([]any(nil), models...)

	for _, rawEntry := range entries {
		entry, ok := isSettingsRecord(rawEntry)
		if !ok {
			continue
		}
		name, _ := entry["name"].(string)
		provider, _ := entry["provider"].(string)
		model, _ := entry["model"].(string)
		if provider == "" || model == "" {
			result.WarningDetails = append(result.WarningDetails, SettingsModelWarning{
				Kind:    "missingProviderModel",
				Name:    name,
				Message: fmt.Sprintf("Settings model %q has no provider/model and was skipped.", name),
			})
			continue
		}
		var providerEntry map[string]any
		if providers != nil {
			providerEntry, _ = providers[provider].(map[string]any)
		}
		apiKey, resolved, secretRef := resolveSettingsAPIKey(entry, providerEntry)
		if !resolved && (isSecretRef(entry["apiKey"]) || (providerEntry != nil && isSecretRef(providerEntry["apiKey"]))) {
			_ = secretRef
			result.WarningDetails = append(result.WarningDetails, SettingsModelWarning{
				Kind: "missingSecretApiKey",
				Name: name,
				Message: fmt.Sprintf(
					"Settings model %q references a $secret apiKey that is not in the shared secret store; "+
						"the model is listed but has no key until the secret is saved again from the settings page.", name),
			})
		}

		var roles []string
		if rawRoles, ok := entry["roles"].([]any); ok {
			for _, rawRole := range rawRoles {
				if role, ok := rawRole.(string); ok {
					if _, valid := validModelRoles[role]; valid {
						roles = append(roles, role)
					}
				}
			}
		}
		converted := map[string]any{
			"name":       name,
			"provider":   provider,
			"model":      model,
			"sourceFile": SETTINGS_MODEL_SOURCE_FILE,
		}
		if apiBase, _ := entry["apiBase"].(string); apiBase != "" {
			converted["apiBase"] = apiBase
		} else if providerEntry != nil {
			if apiBase, _ := providerEntry["apiBase"].(string); apiBase != "" {
				converted["apiBase"] = apiBase
			}
		}
		if resolved {
			converted["apiKey"] = apiKey
		}
		if len(roles) > 0 {
			converted["roles"] = toAnySlice(roles)
		}
		if capabilities := convertCapabilities(entry["capabilities"]); len(capabilities) > 0 {
			converted["capabilities"] = toAnySlice(capabilities)
		}
		if completionOptions, ok := isSettingsRecord(entry["completionOptions"]); ok {
			converted["defaultCompletionOptions"] = completionOptions
		}
		if requestOptions, ok := isSettingsRecord(entry["requestOptions"]); ok {
			converted["requestOptions"] = requestOptions
		}
		if chatOptions, ok := isSettingsRecord(entry["chatOptions"]); ok {
			converted["chatOptions"] = chatOptions
		}
		if contextLength, ok := entry["contextLength"].(float64); ok {
			converted["contextLength"] = contextLength
		}

		result.SettingsModelNames = append(result.SettingsModelNames, name)
		replaced := false
		for i, existing := range models {
			if existingMap, ok := existing.(map[string]any); ok {
				if existingName, _ := existingMap["name"].(string); existingName == name {
					models[i] = converted
					replaced = true
					break
				}
			}
		}
		if !replaced {
			models = append(models, converted)
		}
	}

	merged := make(map[string]any, len(config)+1)
	for key, value := range config {
		merged[key] = value
	}
	merged["models"] = models
	result.Config = merged
	for _, warning := range result.WarningDetails {
		result.Warnings = append(result.Warnings, warning.Message)
	}
	return merged, result
}

func toAnySlice(list []string) []any {
	out := make([]any, len(list))
	for i, item := range list {
		out[i] = item
	}
	return out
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
