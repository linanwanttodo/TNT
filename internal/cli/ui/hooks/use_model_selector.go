// 模型选择：切换模型服务、把选择写入配置文件，并通过系统消息反馈结果。
//
// 来源：extensions/cli/src/ui/hooks/useModelSelector.ts
package hooks

import (
	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/cli/ui/types"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// ModelSelectorMessage 是写入聊天历史的系统消息。
type ModelSelectorMessage struct {
	Role        string
	Content     string
	MessageType string
}

// UseModelSelectorProps 是选择器的回调与关闭当前屏幕的能力。
type UseModelSelectorProps struct {
	OnMessage          func(ModelSelectorMessage)
	OnModelSwitch      func()
	OnRefreshUI        func()
	CloseCurrentScreen func()
}

// ModelSelectorHook 是 useModelSelector 的状态对象。
type ModelSelectorHook struct {
	props UseModelSelectorProps
}

// UseModelSelector 创建模型选择 hook 状态对象。
func UseModelSelector(props UseModelSelectorProps) *ModelSelectorHook {
	return &ModelSelectorHook{props: props}
}

func (h *ModelSelectorHook) message(content string) {
	if h.props.OnMessage != nil {
		h.props.OnMessage(ModelSelectorMessage{Role: "system", Content: content, MessageType: "system"})
	}
}

// HandleModelSelect 切换模型并保存选择；失败时以系统消息反馈。
func (h *ModelSelectorHook) HandleModelSelect(model types.ModelOption) {
	if h.props.CloseCurrentScreen != nil {
		h.props.CloseCurrentScreen()
	}
	if _, err := services.Services.Model.SwitchModel(model.Index); err != nil {
		h.message(i18n.T("models.switchFailed", map[string]any{"reason": err.Error()}))
		return
	}
	modelInfo := services.Services.Model.GetModelInfo()
	currentState := services.Services.Model.GetState()
	services.ServiceContainer.Set(services.ServiceNames["MODEL"], currentState)

	// 选择存在配置文件里，与模型定义相邻。
	if modelInfo != nil && modelInfo.Name != "" {
		configState := services.Services.Config.GetState()
		configPath := coreconfig.DefaultConfigPath()
		if configState.ConfigPath != nil && *configState.ConfigPath != "" {
			configPath = *configState.ConfigPath
		}
		if err := coreconfig.WriteSelectedModelName(modelInfo.Name, configPath); err != nil {
			h.message(i18n.T("models.selectionSaveFailed", map[string]any{
				"model":  modelInfo.Name,
				"reason": err.Error(),
			}))
		} else {
			selected := modelInfo.Name
			configState.SelectedModel = &selected
			services.ServiceContainer.Set(services.ServiceNames["CONFIG"], configState)
		}
	}

	modelName := ""
	if modelInfo != nil {
		modelName = modelInfo.Name
	}
	h.message(i18n.T("models.switched", map[string]any{"model": modelName}))
	if h.props.OnModelSwitch != nil {
		h.props.OnModelSwitch()
	}
	if h.props.OnRefreshUI != nil {
		h.props.OnRefreshUI()
	}
}
