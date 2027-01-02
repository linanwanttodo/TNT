// 内置的 OpenCode Zen 免费模型（来自 models.dev opencode 提供方的零价模型），
// 不登录也能直接使用；有 OPENCODE_API_KEY 时用户可自行在 config.yaml 添加更多模型。
package services

import "github.com/linanwanttodo/TNT/internal/core/config"

func builtinOpencodeFreeModels() []config.ModelConfig {
	const apiBase = "https://opencode.ai/zen/v1"
	models := make([]config.ModelConfig, 0, 60)
	models = append(models, config.ModelConfig{Name: "beam-free", Model: "beam-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "big-pickle", Model: "big-pickle", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(200000), MaxTokens: intPtrOrNil(32000), Free: true})
	models = append(models, config.ModelConfig{Name: "cat-jam-free", Model: "cat-jam-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "crouton-alpha-free", Model: "crouton-alpha-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(270000), Free: true})
	models = append(models, config.ModelConfig{Name: "crux-alpha-free", Model: "crux-alpha-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "deepseek-v4-flash-free", Model: "deepseek-v4-flash-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(200000), MaxTokens: intPtrOrNil(128000), Free: true})
	models = append(models, config.ModelConfig{Name: "deepseek-v4.1-flash-free", Model: "deepseek-v4.1-flash-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(200000), MaxTokens: intPtrOrNil(32000), Free: true})
	models = append(models, config.ModelConfig{Name: "exo-free", Model: "exo-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "fledge-alpha-free", Model: "fledge-alpha-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "flint-40b-free", Model: "flint-40b-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(262144), MaxTokens: intPtrOrNil(65536), Free: true})
	models = append(models, config.ModelConfig{Name: "flint-v1.1-free", Model: "flint-v1.1-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(262144), MaxTokens: intPtrOrNil(262144), Free: true})
	models = append(models, config.ModelConfig{Name: "glm-4.7-free", Model: "glm-4.7-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(202752), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "glm-5-free", Model: "glm-5-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(202752), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "glm-5.3-flash-free", Model: "glm-5.3-flash-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(200000), MaxTokens: intPtrOrNil(32000), Free: true})
	models = append(models, config.ModelConfig{Name: "grok-code", Model: "grok-code", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(256000), MaxTokens: intPtrOrNil(256000), Free: true})
	models = append(models, config.ModelConfig{Name: "hy3-free", Model: "hy3-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(190000), MaxTokens: intPtrOrNil(64000), Free: true})
	models = append(models, config.ModelConfig{Name: "hy3-preview-free", Model: "hy3-preview-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(256000), MaxTokens: intPtrOrNil(64000), Free: true})
	models = append(models, config.ModelConfig{Name: "hy4-flash-free", Model: "hy4-flash-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(65536), Free: true})
	models = append(models, config.ModelConfig{Name: "iceman-free", Model: "iceman-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(262144), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "inkling-2-small-free", Model: "inkling-2-small-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(262144), Free: true})
	models = append(models, config.ModelConfig{Name: "kimi-k2.5-free", Model: "kimi-k2.5-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(262144), MaxTokens: intPtrOrNil(262144), Free: true})
	models = append(models, config.ModelConfig{Name: "laguna-s-2.1-free", Model: "laguna-s-2.1-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(256000), MaxTokens: intPtrOrNil(32000), Free: true})
	models = append(models, config.ModelConfig{Name: "ling-2.6-flash-free", Model: "ling-2.6-flash-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(262100), MaxTokens: intPtrOrNil(32800), Free: true})
	models = append(models, config.ModelConfig{Name: "ling-3.0-flash-fin-free", Model: "ling-3.0-flash-fin-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(262144), MaxTokens: intPtrOrNil(32768), Free: true})
	models = append(models, config.ModelConfig{Name: "ling-3.0-flash-free", Model: "ling-3.0-flash-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(262144), MaxTokens: intPtrOrNil(32768), Free: true})
	models = append(models, config.ModelConfig{Name: "ling-3.0-tiny-free", Model: "ling-3.0-tiny-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(262144), MaxTokens: intPtrOrNil(32768), Free: true})
	models = append(models, config.ModelConfig{Name: "ling-3.1-flash-free", Model: "ling-3.1-flash-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(262144), MaxTokens: intPtrOrNil(32768), Free: true})
	models = append(models, config.ModelConfig{Name: "ll-alpha-free", Model: "ll-alpha-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(262144), MaxTokens: intPtrOrNil(65536), Free: true})
	models = append(models, config.ModelConfig{Name: "longcat-2.0-free", Model: "longcat-2.0-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1000000), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "longcat-2.5-free", Model: "longcat-2.5-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1000000), MaxTokens: intPtrOrNil(262144), Free: true})
	models = append(models, config.ModelConfig{Name: "longcat-2.5-preview-free", Model: "longcat-2.5-preview-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1000000), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "mimo-v2-flash-free", Model: "mimo-v2-flash-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(262144), MaxTokens: intPtrOrNil(65536), Free: true})
	models = append(models, config.ModelConfig{Name: "mimo-v2-omni-free", Model: "mimo-v2-omni-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(262144), MaxTokens: intPtrOrNil(64000), Free: true})
	models = append(models, config.ModelConfig{Name: "mimo-v2-pro-free", Model: "mimo-v2-pro-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(64000), Free: true})
	models = append(models, config.ModelConfig{Name: "mimo-v2.5-free", Model: "mimo-v2.5-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(200000), MaxTokens: intPtrOrNil(32000), Free: true})
	models = append(models, config.ModelConfig{Name: "mimo-v2.6-flash-free", Model: "mimo-v2.6-flash-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(200000), MaxTokens: intPtrOrNil(32000), Free: true})
	models = append(models, config.ModelConfig{Name: "minimax-m2.1-free", Model: "minimax-m2.1-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(204800), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "minimax-m2.5-free", Model: "minimax-m2.5-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(204800), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "minimax-m3-free", Model: "minimax-m3-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(200000), MaxTokens: intPtrOrNil(32000), Free: true})
	models = append(models, config.ModelConfig{Name: "minimax-m3.1-flash-free", Model: "minimax-m3.1-flash-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1000000), MaxTokens: intPtrOrNil(524288), Free: true})
	models = append(models, config.ModelConfig{Name: "muse-ember-1.1-free", Model: "muse-ember-1.1-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(270000), Free: true})
	models = append(models, config.ModelConfig{Name: "muse-spark-1.2-contributor-free", Model: "muse-spark-1.2-contributor-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "muse-spark-1.3-contributor-free", Model: "muse-spark-1.3-contributor-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "nemotron-3-super-free", Model: "nemotron-3-super-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(204800), MaxTokens: intPtrOrNil(128000), Free: true})
	models = append(models, config.ModelConfig{Name: "nemotron-3-ultra-free", Model: "nemotron-3-ultra-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1000000), MaxTokens: intPtrOrNil(128000), Free: true})
	models = append(models, config.ModelConfig{Name: "nemotron-3.5-lightning-free", Model: "nemotron-3.5-lightning-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(262144), MaxTokens: intPtrOrNil(262144), Free: true})
	models = append(models, config.ModelConfig{Name: "nemotron-3.5-super-vl-free", Model: "nemotron-3.5-super-vl-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "north-mini-code-free", Model: "north-mini-code-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(256000), MaxTokens: intPtrOrNil(64000), Free: true})
	models = append(models, config.ModelConfig{Name: "pulse-alpha-free", Model: "pulse-alpha-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "qwen3.6-plus-free", Model: "qwen3.6-plus-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(262144), MaxTokens: intPtrOrNil(65536), Free: true})
	models = append(models, config.ModelConfig{Name: "qwen4-max-free", Model: "qwen4-max-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1000000), MaxTokens: intPtrOrNil(262144), Free: true})
	models = append(models, config.ModelConfig{Name: "ring-2.6-1t-free", Model: "ring-2.6-1t-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(262000), MaxTokens: intPtrOrNil(66000), Free: true})
	models = append(models, config.ModelConfig{Name: "seaglass-alpha-free", Model: "seaglass-alpha-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "space-bunny-free", Model: "space-bunny-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(524288), Free: true})
	models = append(models, config.ModelConfig{Name: "step-5-preview-free", Model: "step-5-preview-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1000000), MaxTokens: intPtrOrNil(65536), Free: true})
	models = append(models, config.ModelConfig{Name: "subq-savant-1.4-free", Model: "subq-savant-1.4-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(4194304), MaxTokens: intPtrOrNil(4194304), Free: true})
	models = append(models, config.ModelConfig{Name: "tidepool-alpha-free", Model: "tidepool-alpha-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "tinsel-alpha-free", Model: "tinsel-alpha-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1048576), MaxTokens: intPtrOrNil(524288), Free: true})
	models = append(models, config.ModelConfig{Name: "trinity-large-preview-free", Model: "trinity-large-preview-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(131072), MaxTokens: intPtrOrNil(131072), Free: true})
	models = append(models, config.ModelConfig{Name: "x-preview-f-free", Model: "x-preview-f-free", Provider: "opencode", APIBase: apiBase, ContextLength: intPtrOrNil(1000000), MaxTokens: intPtrOrNil(131072), Free: true})
	return models
}

func intPtrOrNil(value int) *int {
	if value <= 0 {
		return nil
	}
	return &value
}
