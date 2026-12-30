// 各界面共享的已配置模型目录：一个 LLM 可能出现在多个角色桶里，
// 目录确保每个实例只出现一次并带上它声明过的角色并集。
//
// 来源：core/config/modelCatalog.ts
package config

import "github.com/linanwanttodo/TNT/internal/core"

// ModelInstance 是模型目录使用的 ILLM 字段视图。
// shortcut: Go 的 core.ILLM 接口只声明行为，这里先用结构体承载目录需要的字段，
// 待 batch 06 的具体 LLM 类型落盘后可改为适配器。
type ModelInstance struct {
	ProviderName           string
	UnderlyingProviderName string
	Model                  string
	Title                  string
	APIKey                 string
	APIBase                string
	ContextLength          int
	KnownContextLength     int
	Template               core.TemplateType
	CompletionOptions      *core.BaseCompletionOptions
	BaseAgentSystemMessage string
	BasePlanSystemMessage  string
	BaseChatSystemMessage  string
	RequestOptions         *core.RequestOptions
	PromptTemplates        map[string]core.PromptTemplate
	Capabilities           *core.ModelCapability
	Roles                  []string
	ConfigurationStatus    string
	APIKeyLocation         string
	EnvSecretLocations     map[string]string
	SourceFile             string
	IsFromAutoDetect       bool
	ToolOverrides          []core.ToolOverride
}

func (m *ModelInstance) GetConfigurationStatus() string {
	return m.ConfigurationStatus
}

func catalogBoolPtr(v bool) *bool { return &v }

// LLMToSerializedModelDescription 把模型实例转成发给 webview 的序列化描述。
func LLMToSerializedModelDescription(llm *ModelInstance) core.ModelDescription {
	title := llm.Title
	if title == "" {
		title = llm.Model
	}
	// 来自 settings 的模型解析出的密钥（$secret/$env/明文）绝不进入 webview；
	// hasApiKey 是选择器唯一需要的事实。config 文件模型保持历史序列化。
	apiKey := llm.APIKey
	if llm.SourceFile == "settings.json" {
		apiKey = ""
	}
	hasAPIKey := llm.APIKey != ""
	return core.ModelDescription{
		Provider:               llm.ProviderName,
		UnderlyingProviderName: llm.UnderlyingProviderName,
		Model:                  llm.Model,
		Title:                  title,
		APIKey:                 apiKey,
		HasAPIKey:              catalogBoolPtr(hasAPIKey),
		APIBase:                llm.APIBase,
		ContextLength:          llm.ContextLength,
		Template:               llm.Template,
		CompletionOptions:      llm.CompletionOptions,
		BaseAgentSystemMessage: llm.BaseAgentSystemMessage,
		BasePlanSystemMessage:  llm.BasePlanSystemMessage,
		BaseChatSystemMessage:  llm.BaseChatSystemMessage,
		RequestOptions:         llm.RequestOptions,
		PromptTemplates:        SerializePromptTemplates(llm.PromptTemplates),
		Capabilities:           llm.Capabilities,
		Roles:                  llm.Roles,
		ConfigurationStatus:    llm.ConfigurationStatus,
		APIKeyLocation:         llm.APIKeyLocation,
		EnvSecretLocations:     llm.EnvSecretLocations,
		SourceFile:             llm.SourceFile,
		IsFromAutoDetect:       llm.IsFromAutoDetect,
		ToolOverrides:          llm.ToolOverrides,
	}
}

// DedupeRoleModels 按指针身份去重，保留首次出现的顺序。
func DedupeRoleModels(modelsByRole map[string][]*ModelInstance) []*ModelInstance {
	seen := map[*ModelInstance]struct{}{}
	var models []*ModelInstance
	for _, roleModels := range modelsByRole {
		for _, llm := range roleModels {
			if llm == nil {
				continue
			}
			if _, ok := seen[llm]; ok {
				continue
			}
			seen[llm] = struct{}{}
			models = append(models, llm)
		}
	}
	return models
}

// SerializedModelCatalog 是发给 webview 的目录：每个模型一次，无密钥。
func SerializedModelCatalog(modelsByRole map[string][]*ModelInstance) []core.ModelDescription {
	models := DedupeRoleModels(modelsByRole)
	out := make([]core.ModelDescription, len(models))
	for i, llm := range models {
		out[i] = LLMToSerializedModelDescription(llm)
	}
	return out
}

// ConfiguredModelDescriptions 返回宿主侧完整目录（含密钥字段），供按角色调用的引擎使用。
func ConfiguredModelDescriptions(modelsByRole map[string][]*ModelInstance) []core.ModelDescription {
	models := DedupeRoleModels(modelsByRole)
	out := make([]core.ModelDescription, len(models))
	for i, llm := range models {
		title := llm.Title
		if title == "" {
			title = llm.Model
		}
		out[i] = core.ModelDescription{
			Title:                  title,
			Provider:               llm.ProviderName,
			UnderlyingProviderName: llm.UnderlyingProviderName,
			Model:                  llm.Model,
			APIKey:                 llm.APIKey,
			APIBase:                llm.APIBase,
			Roles:                  llm.Roles,
			ContextLength:          llm.KnownContextLength,
			CompletionOptions:      llm.CompletionOptions,
			RequestOptions:         llm.RequestOptions,
			BaseAgentSystemMessage: llm.BaseAgentSystemMessage,
			BasePlanSystemMessage:  llm.BasePlanSystemMessage,
			BaseChatSystemMessage:  llm.BaseChatSystemMessage,
		}
	}
	return out
}

// modelInstanceDescription 兼容旧名（与 LLMToSerializedModelDescription 等价）。
func modelInstanceDescription(llm *ModelInstance) core.ModelDescription {
	return LLMToSerializedModelDescription(llm)
}
