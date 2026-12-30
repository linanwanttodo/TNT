// 把统一设置中的 models 合并进运行时配置表：按 name 覆盖、新名字追加、
// 统一走同一套密钥解析路径（明文 / $env / $secret）。
//
// 来源：core/settings/settingsModels.ts
package settings

import (
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	config_yaml "github.com/linanwanttodo/TNT/internal/packages/config_yaml"
)

// SETTINGS_MODEL_SOURCE_FILE 是转换后模型条目标记的来源文件。
const SETTINGS_MODEL_SOURCE_FILE = "settings.json"

var settingsModelRoles = func() map[string]struct{} {
	out := map[string]struct{}{}
	for _, role := range MODEL_ROLE_VALUES {
		out[role] = struct{}{}
	}
	return out
}()

func isSettingsSecretRef(value any) bool {
	record, ok := asRecord(value)
	if !ok {
		return false
	}
	_, ok = record["$secret"].(string)
	return ok
}

func convertCapabilities(value any) []string {
	if list, ok := anySliceOK(value); ok {
		out := []string{}
		for _, entry := range list {
			if text, ok := entry.(string); ok {
				out = append(out, text)
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	}
	if record, ok := asRecord(value); ok {
		out := []string{}
		for name, enabled := range record {
			if enabled == true {
				out = append(out, name)
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	}
	return nil
}

// SettingsModelWarning 是类型化的警告，宿主可本地化文案。
type SettingsModelWarning struct {
	Kind    string `json:"kind"`
	Name    string `json:"name,omitempty"`
	Message string `json:"message"`
}

// SettingsModelsMergeResult 是合并结果。
type SettingsModelsMergeResult struct {
	Config             config_yaml.AssistantUnrolled
	Warnings           []string
	WarningDetails     []SettingsModelWarning
	DefaultModelName   string
	ModelRoles         map[string]string
	SettingsModelNames []string
}

// MergeSettingsModelsIntoConfigOptions 是合并参数。
type MergeSettingsModelsIntoConfigOptions struct {
	GlobalDir        string
	Cwd              string
	SecretStore      SecretStorePort
	IsProjectTrusted func(cwd string) bool
}

// MergeSettingsModelsIntoConfig 把设置模型合入展开后的配置；永不因坏设置抛错。
func MergeSettingsModelsIntoConfig(base config_yaml.AssistantUnrolled, options MergeSettingsModelsIntoConfigOptions) SettingsModelsMergeResult {
	warningDetails := []SettingsModelWarning{}
	store := options.SecretStore
	if store == nil {
		store = CreateSharedSecretStore(options.GlobalDir)
	}
	service := NewSettingsService(SettingsServiceOptions{
		GlobalDir:        options.GlobalDir,
		Cwd:              options.Cwd,
		SecretStore:      store,
		IsProjectTrusted: options.IsProjectTrusted,
	})
	loaded := service.Load()
	settings := loaded.Settings
	for _, loadError := range loaded.Errors {
		if len(loadError.Key) >= 6 && loadError.Key[:6] == "models" {
			warningDetails = append(warningDetails, SettingsModelWarning{
				Kind:    "invalidModelField",
				Message: fmt.Sprintf("Ignoring invalid settings model field %s: %s", loadError.Key, loadError.Message),
			})
		}
	}

	entries := []map[string]any{}
	if list, ok := anySliceOK(settings["models"]); ok {
		for _, entry := range list {
			if entryMap, ok := asRecord(entry); ok {
				entries = append(entries, entryMap)
			}
		}
	}
	defaultModelName := ""
	if model, ok := settings["model"].(string); ok && model != "" {
		defaultModelName = model
	}
	modelRoles := map[string]string{}
	if roles, ok := asRecord(settings["modelRoles"]); ok {
		for role, name := range roles {
			if text, ok := name.(string); ok && len(text) > 0 {
				modelRoles[role] = text
			}
		}
	}

	warningsOf := func() []string {
		out := make([]string, 0, len(warningDetails))
		for _, warning := range warningDetails {
			out = append(out, warning.Message)
		}
		return out
	}
	rolesOrNil := func() map[string]string {
		if len(modelRoles) > 0 {
			return modelRoles
		}
		return nil
	}

	if len(entries) == 0 {
		return SettingsModelsMergeResult{
			Config:             base,
			Warnings:           warningsOf(),
			WarningDetails:     warningDetails,
			DefaultModelName:   defaultModelName,
			ModelRoles:         rolesOrNil(),
			SettingsModelNames: []string{},
		}
	}

	models := append([]config_yaml.ModelConfig{}, base.Models...)
	settingsModelNames := []string{}
	for _, entry := range entries {
		converted, ok := convertSettingsModel(service, settings, entry, &warningDetails)
		if !ok {
			continue
		}
		settingsModelNames = append(settingsModelNames, converted.Name)
		replaced := false
		for i := range models {
			if models[i].Name == converted.Name {
				models[i] = converted
				replaced = true
				break
			}
		}
		if !replaced {
			models = append(models, converted)
		}
	}
	merged := base
	merged.Models = models
	return SettingsModelsMergeResult{
		Config:             merged,
		Warnings:           warningsOf(),
		WarningDetails:     warningDetails,
		DefaultModelName:   defaultModelName,
		ModelRoles:         rolesOrNil(),
		SettingsModelNames: settingsModelNames,
	}
}

func convertSettingsModel(
	service *SettingsService,
	settings map[string]any,
	entry map[string]any,
	warningDetails *[]SettingsModelWarning,
) (config_yaml.ModelConfig, bool) {
	name, _ := entry["name"].(string)
	provider, _ := entry["provider"].(string)
	modelName, _ := entry["model"].(string)
	if provider == "" || modelName == "" {
		*warningDetails = append(*warningDetails, SettingsModelWarning{
			Kind:    "missingProviderModel",
			Name:    name,
			Message: fmt.Sprintf("Settings model %q has no provider/model and was skipped.", name),
		})
		return config_yaml.ModelConfig{}, false
	}
	var providerEntry map[string]any
	if providers, ok := asRecord(settings["providers"]); ok {
		providerEntry, _ = asRecord(providers[provider])
	}
	apiKey, hasAPIKey := service.ResolveModelApiKey(entry)
	if !hasAPIKey && (isSettingsSecretRef(entry["apiKey"]) || (providerEntry != nil && isSettingsSecretRef(providerEntry["apiKey"]))) {
		*warningDetails = append(*warningDetails, SettingsModelWarning{
			Kind: "missingSecretApiKey",
			Name: name,
			Message: fmt.Sprintf(
				"Settings model %q references a $secret apiKey that is not in the shared secret store; the model is listed but has no key until the secret is saved again from the settings page.",
				name,
			),
		})
	}
	roles := []string{}
	rawRoles, _ := anySliceOK(entry["roles"])
	for _, role := range rawRoles {
		if text, ok := role.(string); ok {
			if _, valid := settingsModelRoles[text]; valid {
				roles = append(roles, text)
			}
		}
	}
	var completionOptions *config_yaml.YamlCompletionOptions
	if record, ok := asRecord(entry["completionOptions"]); ok {
		completionOptions = &config_yaml.YamlCompletionOptions{}
		if value, ok := asNumber(record["contextLength"]); ok {
			intValue := int(value)
			completionOptions.ContextLength = &intValue
		}
		if value, ok := asNumber(record["maxTokens"]); ok {
			intValue := int(value)
			completionOptions.MaxTokens = &intValue
		}
	}
	var contextLength *int
	if value, ok := asNumber(entry["contextLength"]); ok {
		intValue := int(value)
		contextLength = &intValue
	}
	apiBase, _ := entry["apiBase"].(string)
	if apiBase == "" && providerEntry != nil {
		apiBase, _ = providerEntry["apiBase"].(string)
	}
	var requestOptions *core.RequestOptions
	if record, ok := asRecord(entry["requestOptions"]); ok {
		requestOptions = &core.RequestOptions{}
		if headers, ok := asRecord(record["headers"]); ok {
			requestOptions.Headers = map[string]string{}
			for key, value := range headers {
				if text, ok := value.(string); ok {
					requestOptions.Headers[key] = text
				}
			}
		}
		if timeout, ok := asNumber(record["timeout"]); ok {
			requestOptions.Timeout = int(timeout)
		}
		if proxy, ok := record["proxy"].(string); ok {
			requestOptions.Proxy = proxy
		}
		if values, ok := anySliceOK(record["noProxy"]); ok {
			for _, value := range values {
				if text, ok := value.(string); ok {
					requestOptions.NoProxy = append(requestOptions.NoProxy, text)
				}
			}
		}
	}
	model := config_yaml.ModelConfig{
		Name:                     name,
		Provider:                 provider,
		Model:                    modelName,
		APIBase:                  apiBase,
		APIKey:                   apiKey,
		Roles:                    roles,
		Capabilities:             convertCapabilities(entry["capabilities"]),
		DefaultCompletionOptions: completionOptions,
		ContextLength:            contextLength,
		RequestOptions:           requestOptions,
		SourceFile:               SETTINGS_MODEL_SOURCE_FILE,
	}
	return model, true
}
