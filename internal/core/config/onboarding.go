// 本地/远程 provider 的 onboard 模型模板。
//
// 这些模型定义曾通过 `uses:` slug 从上游包 hub 解析（如 anthropic/claude-sonnet-4-6）；
// slug 解析已移除，所以完整内联在这里，用 apiKey 替换各块的 `${{ inputs.*_API_KEY }}` 占位符。
//
// 来源：core/config/onboarding.ts
package config

// 本地 Ollama onboarding 模型常量。
const (
	LOCAL_ONBOARDING_PROVIDER_TITLE   = "Ollama"
	LOCAL_ONBOARDING_FIM_MODEL        = "qwen2.5-coder:1.5b-base"
	LOCAL_ONBOARDING_FIM_TITLE        = "Qwen2.5-Coder 1.5B"
	LOCAL_ONBOARDING_CHAT_MODEL       = "llama3.1:8b"
	LOCAL_ONBOARDING_CHAT_TITLE       = "Llama 3.1 8B"
	LOCAL_ONBOARDING_EMBEDDINGS_MODEL = "nomic-embed-text:latest"
	LOCAL_ONBOARDING_EMBEDDINGS_TITLE = "Nomic Embed"
)

// ConfigYaml 是 config.yaml 文档的运行时视图：保留原始字段（Raw）并单独建模模型表。
type ConfigYaml struct {
	Raw    map[string]any
	Models []OnboardingModel
}

// OnboardingModel 复用 config.go 定义的 ModelConfig（onboarding 写入的字段都在其中）。
type OnboardingModel = ModelConfig

func onboardingIntPtr(v int) *int { return &v }

func onboardingOptions(contextLength, maxTokens int) *YamlCompletionOptions {
	return &YamlCompletionOptions{
		ContextLength: onboardingIntPtr(contextLength),
		MaxTokens:     onboardingIntPtr(maxTokens),
	}
}

func anthropicOnboardingModels(apiKey string) []OnboardingModel {
	return []OnboardingModel{
		{
			Name: "Claude Sonnet 4.6", Provider: "anthropic", Model: "claude-sonnet-4-6", APIKey: apiKey,
			Roles:                    []string{"chat", "edit", "apply"},
			DefaultCompletionOptions: onboardingOptions(1000000, 128000),
			Capabilities:             []string{"tool_use", "image_input"},
		},
		{
			Name: "Claude Opus 4.6", Provider: "anthropic", Model: "claude-opus-4-6", APIKey: apiKey,
			Roles:                    []string{"chat", "edit", "apply"},
			DefaultCompletionOptions: onboardingOptions(1000000, 128000),
			Capabilities:             []string{"tool_use", "image_input"},
		},
	}
}

func openAIOnboardingModels(apiKey string) []OnboardingModel {
	return []OnboardingModel{
		{
			Name: "OpenAI GPT-4.1", Provider: "openai", Model: "gpt-4.1-2025-04-14", APIKey: apiKey,
			Roles:                    []string{"chat", "edit", "apply"},
			DefaultCompletionOptions: onboardingOptions(1047576, 32768),
		},
		{
			Name: "o3", Provider: "openai", Model: "o3", APIKey: apiKey,
			Roles:                    []string{"chat"},
			DefaultCompletionOptions: onboardingOptions(200000, 100000),
			Capabilities:             []string{"image_input"},
		},
		{
			Name: "OpenAI GPT-4.1 mini", Provider: "openai", Model: "gpt-4.1-mini-2025-04-14", APIKey: apiKey,
			Roles:                    []string{"chat", "edit", "apply"},
			DefaultCompletionOptions: onboardingOptions(1047576, 32768),
		},
	}
}

func geminiOnboardingModels(apiKey string) []OnboardingModel {
	return []OnboardingModel{
		{
			Name: "Gemini 3 Pro Preview", Provider: "gemini", Model: "gemini-3-pro-preview", APIKey: apiKey,
			Roles:                    []string{"chat", "edit", "apply"},
			DefaultCompletionOptions: onboardingOptions(1048576, 65536),
			Capabilities:             []string{"tool_use", "image_input"},
		},
		{
			Name: "Gemini 3 Flash Preview", Provider: "gemini", Model: "gemini-3-flash-preview", APIKey: apiKey,
			Roles:                    []string{"chat", "edit", "apply"},
			DefaultCompletionOptions: onboardingOptions(1048576, 65536),
			Capabilities:             []string{"tool_use", "image_input"},
		},
	}
}

// SetupLocalConfig 把本地 Ollama 模型插到已有模型前面。
func SetupLocalConfig(config ConfigYaml) ConfigYaml {
	models := []OnboardingModel{
		{
			Name: LOCAL_ONBOARDING_CHAT_TITLE, Provider: "ollama", Model: LOCAL_ONBOARDING_CHAT_MODEL,
			Roles: []string{"chat", "edit", "apply"},
		},
		{
			Name: LOCAL_ONBOARDING_FIM_TITLE, Provider: "ollama", Model: LOCAL_ONBOARDING_FIM_MODEL,
			Roles: []string{"autocomplete"},
		},
		{
			Name: LOCAL_ONBOARDING_EMBEDDINGS_TITLE, Provider: "ollama", Model: LOCAL_ONBOARDING_EMBEDDINGS_MODEL,
			Roles: []string{"embed"},
		},
	}
	models = append(models, config.Models...)
	config.Models = models
	return config
}

// SetupProviderConfig 更新已有模型的 apiKey，并追加缺失的新模型。
func SetupProviderConfig(config ConfigYaml, provider, apiKey string) (ConfigYaml, error) {
	var newModels []OnboardingModel
	switch provider {
	case "openai":
		newModels = openAIOnboardingModels(apiKey)
	case "anthropic":
		newModels = anthropicOnboardingModels(apiKey)
	case "gemini":
		newModels = geminiOnboardingModels(apiKey)
	default:
		return config, &onboardingUnknownProviderError{provider: provider}
	}

	existingModels := config.Models
	isSameModel := func(a, b OnboardingModel) bool {
		return a.Provider != "" && b.Provider != "" && a.Provider == b.Provider && a.Model == b.Model
	}
	updatedModels := make([]OnboardingModel, len(existingModels))
	for i, m := range existingModels {
		updatedModels[i] = m
		for _, n := range newModels {
			if isSameModel(m, n) {
				updatedModels[i].APIKey = apiKey
				break
			}
		}
	}
	var modelsToAdd []OnboardingModel
	for _, n := range newModels {
		found := false
		for _, m := range existingModels {
			if isSameModel(m, n) {
				found = true
				break
			}
		}
		if !found {
			modelsToAdd = append(modelsToAdd, n)
		}
	}
	config.Models = append(updatedModels, modelsToAdd...)
	return config, nil
}

type onboardingUnknownProviderError struct{ provider string }

func (e *onboardingUnknownProviderError) Error() string {
	return "Unknown provider: " + e.provider
}
