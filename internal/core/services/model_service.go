// 模型服务：持有当前 LLM API、模型与 assistant 配置；支持按优先来源选择模型、
// 按索引切换、按名称/角色查找模型，并生成子 agent 模型清单。
//
// 来源：core/services/ModelService.ts
package services

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// ModelService 管理模型与 LLM API 状态。
type ModelService struct {
	BaseService[ModelServiceState]
	availableModels []config.ModelConfig
	assistant       *config.AssistantUnrolled
}

// NewModelService 创建模型服务。
func NewModelService() *ModelService {
	service := &ModelService{}
	service.InitBase("ModelService", ModelServiceState{LlmApi: nil, Model: nil, Assistant: nil})
	return service
}

// GetDependencies 声明依赖 config 与 agentFile 服务。
func (s *ModelService) GetDependencies() []string {
	return []string{"config", "agentFile"}
}

func isChatModel(model config.ModelConfig) bool {
	return model.Roles == nil || containsString(model.Roles, "chat")
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

// appendBuiltinOpencodeModels 把内置 OpenCode 免费模型追加到模型清单末尾，
// 用户已配置的同名/同 id 模型不重复加入。
func appendBuiltinOpencodeModels(models []config.ModelConfig) []config.ModelConfig {
	seen := map[string]bool{}
	for _, model := range models {
		seen[model.Provider+"\x00"+modelNameOfModel(model)] = true
		seen[model.Provider+"\x00"+model.Model] = true
	}
	for _, builtin := range builtinOpencodeFreeModels() {
		if seen[builtin.Provider+"\x00"+builtin.Name] {
			continue
		}
		models = append(models, builtin)
		seen[builtin.Provider+"\x00"+builtin.Name] = true
	}
	return models
}

func chatModelsOf(assistant *config.AssistantUnrolled) []config.ModelConfig {
	if assistant == nil {
		return nil
	}
	result := make([]config.ModelConfig, 0, len(assistant.Models))
	for _, model := range assistant.Models {
		if isChatModel(model) {
			result = append(result, model)
		}
	}
	return result
}

func modelNameOfModel(model config.ModelConfig) string {
	if model.Name != "" {
		return model.Name
	}
	return model.Model
}

func defaultLlmFor(assistant config.AssistantUnrolled) (config.BaseLlmApi, config.ModelConfig, error) {
	api, model, err := config.GetLlmApi(assistant)
	if err != nil {
		return nil, config.ModelConfig{}, err
	}
	return api, model, nil
}

// DoInitialize 初始化模型服务：agent file → config 的 model → 持久化键 依次优先。
func (s *ModelService) DoInitialize(assistant config.AssistantUnrolled, agentFileState *AgentFileServiceState, selectedModelName *string) (ModelServiceState, error) {
	util.GetLogger().Debug("ModelService.doInitialize called", map[string]any{
		"hasAssistant": len(assistant.Models) > 0, "assistantModelsCount": len(assistant.Models),
	})
	assistant.Models = appendBuiltinOpencodeModels(assistant.Models)
	s.assistant = &assistant
	s.availableModels = chatModelsOf(&assistant)

	preferredModelName := ""
	modelSource := "default"
	if agentFileState != nil && agentFileState.AgentFileModel != nil && agentFileState.AgentFileModel.Name != "" {
		preferredModelName = agentFileState.AgentFileModel.Name
		modelSource = "agentFile"
	} else if selectedModelName != nil && *selectedModelName != "" {
		preferredModelName = *selectedModelName
		modelSource = "config"
	} else if persisted := utils.GetPersistedModelName(); persisted != nil && *persisted != "" {
		preferredModelName = *persisted
		modelSource = "persisted"
	}

	if preferredModelName != "" {
		modelIndex := -1
		for index, model := range s.availableModels {
			if modelNameOfModel(model) == preferredModelName {
				modelIndex = index
				break
			}
		}
		if modelIndex == -1 {
			util.GetLogger().Warn("Preferred model is not defined in the loaded config", map[string]any{
				"preferredModelName": preferredModelName, "modelSource": modelSource,
			})
			llmApi, model, err := defaultLlmFor(assistant)
			if err != nil {
				return ModelServiceState{}, err
			}
			model = config.ApplyOllamaContextWindow(context.Background(), model)
			return ModelServiceState{LlmApi: llmApi, Model: &model, Assistant: &assistant}, nil
		}
		selected := s.availableModels[modelIndex]
		util.GetLogger().Debug("Using "+modelSource+" model during initialization", map[string]any{
			"modelIndex": modelIndex, "provider": selected.Provider, "name": modelNameOfModel(selected), "modelSource": modelSource,
		})
		llmApi := config.CreateLlmApi(selected)
		if llmApi == nil {
			return ModelServiceState{}, &ModelServiceError{Message: i18n.T("services.llmInitWithSource", map[string]any{"source": modelSource})}
		}
		model := config.ApplyOllamaContextWindow(context.Background(), selected)
		return ModelServiceState{LlmApi: llmApi, Model: &model, Assistant: &assistant}, nil
	}
	llmApi, model, err := defaultLlmFor(assistant)
	if err != nil {
		return ModelServiceState{}, err
	}
	model = config.ApplyOllamaContextWindow(context.Background(), model)
	return ModelServiceState{LlmApi: llmApi, Model: &model, Assistant: &assistant}, nil
}

// ModelServiceError 是模型服务错误。
type ModelServiceError struct{ Message string }

func (e *ModelServiceError) Error() string { return e.Message }

// Initialize 包装初始化。
func (s *ModelService) Initialize(assistant config.AssistantUnrolled, agentFileState *AgentFileServiceState, selectedModelName *string) (ModelServiceState, error) {
	return s.RunInitialize(func() (ModelServiceState, error) {
		return s.DoInitialize(assistant, agentFileState, selectedModelName)
	})
}

// IsReady 检查 LLM API 与模型均已就绪。
func (s *ModelService) IsReady() bool {
	state := s.CurrentState()
	return s.IsInitialized() && state.LlmApi != nil && state.Model != nil
}

// GetState 返回状态副本。
func (s *ModelService) GetState() ModelServiceState {
	return s.CurrentState()
}

// GetModelInfo 返回展示用模型信息。
func (s *ModelService) GetModelInfo() *struct{ Provider, Name string } {
	state := s.CurrentState()
	if state.Model == nil {
		return nil
	}
	name := state.Model.Name
	if name == "" {
		name = "unnamed"
	}
	return &struct{ Provider, Name string }{Provider: state.Model.Provider, Name: name}
}

// ChatModelInfo 是可选聊天模型信息。
type ChatModelInfo struct {
	Provider string
	Name     string
	Index    int
	APIBase  string
	Free     bool
}

// GetAvailableChatModels 返回可用聊天模型列表。
func (s *ModelService) GetAvailableChatModels() []ChatModelInfo {
	models := s.chatModels()
	result := make([]ChatModelInfo, 0, len(models))
	for index, model := range models {
		name := model.Name
		if name == "" {
			name = model.Model
		}
		if name == "" {
			name = "unnamed"
		}
		result = append(result, ChatModelInfo{Provider: model.Provider, Name: name, Index: index, APIBase: model.APIBase, Free: model.Free})
	}
	return result
}

func (s *ModelService) chatModels() []config.ModelConfig {
	state := s.CurrentState()
	if state.Assistant == nil {
		return nil
	}
	return chatModelsOf(state.Assistant)
}

// GetModelContextWindow 返回聊天模型的有效上下文窗口。
func (s *ModelService) GetModelContextWindow(index int) *int {
	models := s.chatModels()
	if index < 0 || index >= len(models) {
		return nil
	}
	model := models[index]
	utilsModel := utils.ModelConfig{Name: model.Name, Model: model.Model, Provider: model.Provider}
	if model.ContextLength != nil {
		value := float64(*model.ContextLength)
		utilsModel.ContextLength = &value
	}
	if model.MaxTokens != nil {
		value := float64(*model.MaxTokens)
		utilsModel.MaxTokens = &value
	}
	limit := utils.GetModelContextLimit(utilsModel, nil)
	return &limit
}

// SwitchModel 按索引切换聊天模型。
func (s *ModelService) SwitchModel(modelIndex int) (ModelServiceState, error) {
	stateValues := s.CurrentState()
	assistant := stateValues.Assistant
	if assistant == nil {
		assistant = s.assistant
	}
	util.GetLogger().Debug("switchModel: Checking state", map[string]any{
		"hasStateAssistant": stateValues.Assistant != nil, "hasInstanceAssistant": s.assistant != nil,
		"isInitialized": s.IsReady(), "modelIndex": modelIndex,
	})
	if assistant == nil {
		util.GetLogger().Error("switchModel: Missing assistant data", map[string]any{"hasAssistant": false})
		return ModelServiceState{}, &ModelServiceError{Message: i18n.T("services.modelServiceNotInitialized", nil)}
	}
	availableModels := chatModelsOf(assistant)
	if modelIndex < 0 || modelIndex >= len(availableModels) {
		return ModelServiceState{}, &ModelServiceError{Message: i18n.T("services.invalidModelIndex", map[string]any{"index": modelIndex, "max": len(availableModels) - 1})}
	}
	selected := availableModels[modelIndex]
	util.GetLogger().Debug("Switching to model", map[string]any{"modelIndex": modelIndex, "provider": selected.Provider, "name": modelNameOfModel(selected)})
	llmApi := config.CreateLlmApi(selected)
	if llmApi == nil {
		return ModelServiceState{}, &ModelServiceError{Message: i18n.T("services.llmInitSelected", nil)}
	}
	model := config.ApplyOllamaContextWindow(context.Background(), selected)
	next := ModelServiceState{LlmApi: llmApi, Model: &model, Assistant: assistant}
	nextState := next
	s.SetCurrentState(ModelServiceState{LlmApi: llmApi, Model: &model, Assistant: assistant})
	nextState = s.CurrentState()
	return nextState, nil
}

// GetCurrentModelIndex 返回当前模型在聊天模型中的索引。
func (s *ModelService) GetCurrentModelIndex() int {
	state := s.CurrentState()
	if state.Model == nil || state.Assistant == nil {
		return -1
	}
	for index, model := range chatModelsOf(state.Assistant) {
		if model.Provider == state.Model.Provider && model.Name == state.Model.Name {
			return index
		}
	}
	return -1
}

// GetModelIndexByName 按名称（可选 provider）找模型索引。
func (s *ModelService) GetModelIndexByName(modelName string, provider string) int {
	state := s.CurrentState()
	if state.Assistant == nil {
		return -1
	}
	for index, model := range chatModelsOf(state.Assistant) {
		name := model.Name
		if name == "" {
			name = model.Model
		}
		if name != modelName {
			continue
		}
		if provider != "" && model.Provider != provider {
			continue
		}
		return index
	}
	return -1
}

// FindConfiguredModel 按名称或模型 id 查找已配置模型。
func FindConfiguredModel(modelState *ModelServiceState, name string) *config.ModelConfig {
	if modelState == nil || modelState.Assistant == nil {
		return nil
	}
	for index := range modelState.Assistant.Models {
		model := &modelState.Assistant.Models[index]
		if model.Name == name || model.Model == name {
			return model
		}
	}
	return nil
}

// FindModelByName 按名称查找模型并构造服务状态。
func FindModelByName(modelState *ModelServiceState, name string) *ModelServiceState {
	match := FindConfiguredModel(modelState, name)
	if match == nil {
		return nil
	}
	model := *match
	return &ModelServiceState{LlmApi: config.CreateLlmApi(model), Model: &model, Assistant: modelState.Assistant}
}

// FindModelByRole 找第一个标记了某角色的已配置模型。
func FindModelByRole(modelState *ModelServiceState, role string) *ModelServiceState {
	if modelState == nil || modelState.Assistant == nil {
		return nil
	}
	for index := range modelState.Assistant.Models {
		model := &modelState.Assistant.Models[index]
		if containsString(model.Roles, role) {
			copied := *model
			return &ModelServiceState{LlmApi: config.CreateLlmApi(copied), Model: &copied, Assistant: modelState.Assistant}
		}
	}
	return nil
}

// GetSubagentModels 返回已配置的子 agent 模型 + 内置角色模型。
func GetSubagentModels(modelState *ModelServiceState) []ModelServiceState {
	entries := []ModelServiceState{}
	if modelState == nil || modelState.Assistant == nil {
		return entries
	}
	configuredModels := []config.ModelConfig{}
	for _, model := range modelState.Assistant.Models {
		if model.Name != "" && containsString(model.Roles, "subagent") {
			configuredModels = append(configuredModels, model)
		}
	}
	for _, model := range configuredModels {
		copied := model
		entries = append(entries, ModelServiceState{LlmApi: config.CreateLlmApi(copied), Model: &copied, Assistant: modelState.Assistant})
	}
	var inheritFrom *config.ModelConfig
	if modelState.Model != nil {
		inheritFrom = modelState.Model
	} else if len(configuredModels) > 0 {
		inheritFrom = &configuredModels[0]
	}
	if inheritFrom != nil {
		declared := map[string]struct{}{}
		for _, entry := range entries {
			if entry.Model != nil {
				declared[entry.Model.Name] = struct{}{}
			}
		}
		for _, agent := range subagent.BUILT_IN_AGENTS {
			if _, ok := declared[agent.Name]; ok {
				continue
			}
			preferredBase := inheritFrom
			if agent.PreferredRole != "" {
				if preferred := FindModelByRole(modelState, agent.PreferredRole); preferred != nil && preferred.Model != nil {
					preferredBase = preferred.Model
				}
			}
			model := *preferredBase
			model.Name = agent.Name
			model.Roles = []string{"subagent"}
			copied := model
			llmApi := config.CreateLlmApi(model)
			if preferredBase == modelState.Model && modelState.LlmApi != nil {
				llmApi = modelState.LlmApi
			}
			entries = append(entries, ModelServiceState{LlmApi: llmApi, Model: &copied, Assistant: modelState.Assistant})
		}
	}
	return entries
}
