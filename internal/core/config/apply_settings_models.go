// 把统一 settings 里的模型并入运行时 modelsByRole，使设置页新增的模型可被选择与调用。
// 来源：core/config/applySettingsModels.ts
package config

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
)

// ApplySettingsModelsResult 是 applySettingsModelsToConfig 的返回值。
type ApplySettingsModelsResult struct {
	Warnings []string
	// DefaultModelName 是 settings.model（跨界面的默认 chat 模型）。
	DefaultModelName string
	// ModelRoles 是 settings.modelRoles（按角色的模型选择名）。
	ModelRoles map[string]string
}

// ApplySettingsModelsOptions 是 applySettingsModelsToConfig 的选项。
type ApplySettingsModelsOptions struct {
	IDE       core.IDE
	UniqueID  string
	LLMLogger core.ILLMLogger
	// GlobalDir 是测试缝；默认全局配置目录（settings 合并内部已按 util.GlobalDir 读取）。
	GlobalDir string
}

// 以下钩子在 llms 包 init 中接入真实 provider；未加载 llms 包时保持空实现。
var (
	llmsFromModelConfigHook = func(ctx context.Context, model ModelConfig, roles []string, uniqueID string, llmLogger core.ILLMLogger, config *core.TntConfig) ([]core.ILLM, error) {
		return nil, nil
	}
	transformersJsEmbeddingsProviderHook = func(title string) core.ILLM { return nil }
)

// SetSettingsModelLoader 由 llms 包注入设置模型构造器。
func SetSettingsModelLoader(fn func(ctx context.Context, model ModelConfig, roles []string, uniqueID string, llmLogger core.ILLMLogger, config *core.TntConfig) ([]core.ILLM, error)) {
	if fn != nil {
		llmsFromModelConfigHook = fn
	}
}

// SetTransformersEmbeddingsProvider 由 llms 包注入内置 embeddings provider 构造器。
func SetTransformersEmbeddingsProvider(fn func(title string) core.ILLM) {
	if fn != nil {
		transformersJsEmbeddingsProviderHook = fn
	}
}

// defaultModelRoles 是 settings 模型未声明 roles 时的默认角色集合。
var defaultModelRoles = []string{"chat", "summarize", "apply", "edit"}

// ApplySettingsModelsToConfig 将 settings.json 中的模型合并进 config.modelsByRole；
// 同名标题的设置模型覆盖配置文件模型。
func ApplySettingsModelsToConfig(ctx context.Context, config *core.TntConfig, options ApplySettingsModelsOptions) ApplySettingsModelsResult {
	var cwd string
	if options.IDE != nil {
		if dirs, err := options.IDE.GetWorkspaceDirs(ctx); err == nil && len(dirs) > 0 && dirs[0] != "" {
			cwd = getCleanUriPath(dirs[0])
		}
	}
	mergedConfig, merged := MergeSettingsModelsIntoConfig(map[string]any{
		"name":   "settings",
		"models": []any{},
	}, cwd)
	warnings := append([]string{}, merged.Warnings...)

	for _, model := range settingsModelsFromMergedMap(mergedConfig) {
		roles := model.Roles
		if len(roles) == 0 {
			roles = defaultModelRoles
		}
		llms, loadErr := llmsFromModelConfigHook(ctx, model, roles, options.UniqueID, options.LLMLogger, config)
		if loadErr != nil {
			warnings = append(warnings, fmt.Sprintf("Failed to load settings model %q: %s", model.Name, loadErr.Error()))
			continue
		}
		if len(llms) == 0 && model.Provider != "transformers.js" {
			warnings = append(warnings, fmt.Sprintf(
				"Settings model %q uses unknown provider %q and cannot run.", model.Name, model.Provider,
			))
			continue
		}
		// 同名标题由 settings 赢：先删掉所有角色桶里同标题的配置模型。
		for role, roleModels := range config.ModelsByRole {
			if roleModels == nil {
				continue
			}
			kept := roleModels[:0]
			for _, existing := range roleModels {
				if existing != nil && llmTitle(existing) == model.Name {
					continue
				}
				kept = append(kept, existing)
			}
			config.ModelsByRole[role] = kept
		}
		for _, role := range roles {
			roleModels, ok := config.ModelsByRole[core.ModelRole(role)]
			if !ok {
				continue
			}
			if role == "embed" && model.Provider == "transformers.js" {
				if provider := transformersJsEmbeddingsProviderHook(model.Name); provider != nil {
					roleModels = append(roleModels, provider)
				}
			} else {
				roleModels = append(roleModels, llms...)
			}
			config.ModelsByRole[core.ModelRole(role)] = roleModels
		}
	}

	return ApplySettingsModelsResult{
		Warnings:         warnings,
		DefaultModelName: merged.DefaultModelName,
		ModelRoles:       merged.ModelRoles,
	}
}

// settingsModelsFromMergedMap 把合并结果里的 models 数组投影成本包的 ModelConfig。
func settingsModelsFromMergedMap(merged map[string]any) []ModelConfig {
	entries, _ := merged["models"].([]any)
	models := make([]ModelConfig, 0, len(entries))
	for _, rawEntry := range entries {
		entry, ok := rawEntry.(map[string]any)
		if !ok {
			continue
		}
		model := ModelConfig{}
		model.Name, _ = entry["name"].(string)
		model.Provider, _ = entry["provider"].(string)
		model.Model, _ = entry["model"].(string)
		model.APIKey, _ = entry["apiKey"].(string)
		model.APIBase, _ = entry["apiBase"].(string)
		model.SourceFile, _ = entry["sourceFile"].(string)
		if roles, ok := entry["roles"].([]any); ok {
			for _, role := range roles {
				if text, ok := role.(string); ok {
					model.Roles = append(model.Roles, text)
				}
			}
		}
		if caps, ok := entry["capabilities"].([]any); ok {
			for _, capability := range caps {
				if text, ok := capability.(string); ok {
					model.Capabilities = append(model.Capabilities, text)
				}
			}
		}
		if contextLength, ok := entry["contextLength"].(float64); ok && contextLength > 0 {
			value := int(contextLength)
			model.ContextLength = &value
		}
		if completion, ok := entry["defaultCompletionOptions"].(map[string]any); ok {
			options := &YamlCompletionOptions{}
			if contextLength, ok := completion["contextLength"].(float64); ok {
				value := int(contextLength)
				options.ContextLength = &value
			}
			if maxTokens, ok := completion["maxTokens"].(float64); ok {
				value := int(maxTokens)
				options.MaxTokens = &value
			}
			model.DefaultCompletionOptions = options
		}
		models = append(models, model)
	}
	return models
}
