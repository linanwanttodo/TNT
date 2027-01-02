// 内置的 OpenCode Zen 当前免费聊天模型（按 OpenCode 模型列表 2027-01 整理，
// 只含当前公开的免费档；旧的/已转付费的免费模型不再默认加入）。
package services

import "github.com/linanwanttodo/TNT/internal/core/config"

func builtinOpencodeFreeModels() []config.ModelConfig {
	const apiBase = "https://opencode.ai/zen/v1"
	models := make([]config.ModelConfig, 0, 10)
	models = append(models, config.ModelConfig{Name: "big-pickle", Model: "big-pickle", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(200000), MaxTokens: intPtrOrNil(32000), Free: true})
	models = append(models, config.ModelConfig{Name: "crux-alpha-free", Model: "crux-alpha-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "deepseek-v4.1-flash-free", Model: "deepseek-v4.1-flash-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(200000), MaxTokens: intPtrOrNil(32000), Free: true})
	models = append(models, config.ModelConfig{Name: "flint-v1.1-free", Model: "flint-v1.1-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(262144), MaxTokens: intPtrOrNil(262144), Free: true})
	models = append(models, config.ModelConfig{Name: "hy4-flash-free", Model: "hy4-flash-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(65536), Free: true})
	models = append(models, config.ModelConfig{Name: "iceman-free", Model: "iceman-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(262144), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "mimo-v2.6-flash-free", Model: "mimo-v2.6-flash-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(200000), MaxTokens: intPtrOrNil(32000), Free: true})
	models = append(models, config.ModelConfig{Name: "muse-ember-1.1-free", Model: "muse-ember-1.1-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(270000), Free: true})
	models = append(models, config.ModelConfig{Name: "nemotron-3.5-lightning-free", Model: "nemotron-3.5-lightning-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(262144), MaxTokens: intPtrOrNil(262144), Free: true})
	models = append(models, config.ModelConfig{Name: "nemotron-3.5-super-vl-free", Model: "nemotron-3.5-super-vl-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(131072), Free: true})
	return models
}

// BuiltinOpencodeFreeModelNames 返回内置 OpenCode 免费模型的名字列表。
func BuiltinOpencodeFreeModelNames() []string {
	models := builtinOpencodeFreeModels()
	names := make([]string, 0, len(models))
	for _, model := range models {
		names = append(names, modelNameOfModel(model))
	}
	return names
}

func intPtrOrNil(value int) *int {
	if value <= 0 {
		return nil
	}
	return &value
}
