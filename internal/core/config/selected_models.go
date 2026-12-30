// 按 profile 校正各角色的模型选择：settings 默认值 / settings.modelRoles /
// globalContext 记录 / 第一个角色模型依次回退，必要时把回退结果写回 globalContext。
//
// 来源：core/config/selectedModels.ts
package config

import (
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// modelRolesOrder 是 TS 中参与校正的角色顺序（决定写回时的字段顺序语义）。
var modelRolesOrder = []string{
	"autocomplete", "apply", "edit", "embed", "rerank", "chat",
	"summarize", "title", "classify", "subagent", "search", "advisor", "commitMessage",
}

// ModelSelectionConfig 是角色校正需要的配置视图（对应 TntConfig 的两个角色映射）。
type ModelSelectionConfig struct {
	ModelsByRole        map[string][]*ModelInstance
	SelectedModelByRole map[string]*ModelInstance
}

// RectifySelectedModelsFromGlobalContext 为每个角色选出可用模型，并把回退结果写回全局上下文。
func RectifySelectedModelsFromGlobalContext(
	config *ModelSelectionConfig,
	profileID string,
	settingsDefaultModel string,
	settingsModelRoles map[string]string,
) *ModelSelectionConfig {
	if config == nil {
		return nil
	}
	configCopy := &ModelSelectionConfig{
		ModelsByRole:        config.ModelsByRole,
		SelectedModelByRole: map[string]*ModelInstance{},
	}
	for role, model := range config.SelectedModelByRole {
		configCopy.SelectedModelByRole[role] = model
	}

	globalContext := &util.GlobalContext{}
	currentForProfile := map[string]*string{}
	if value, ok := globalContext.Get("selectedModelsByProfileId"); ok {
		if selections := selectionsFromValue(value); selections != nil {
			currentForProfile = selections[profileID]
		}
	}
	var allSelections map[string]util.GlobalContextModelSelections
	if value, ok := globalContext.Get("selectedModelsByProfileId"); ok {
		allSelections = selectionsFromValue(value)
	}

	fellBack := false

	roleModels := func(role string) []*ModelInstance {
		if config.ModelsByRole == nil {
			return nil
		}
		return config.ModelsByRole[role]
	}

	for _, role := range modelRolesOrder {
		var newModel *ModelInstance
		configuredRoleModel := settingsModelRoles[role]
		if configuredRoleModel != "" {
			for _, m := range roleModels(role) {
				if m != nil && (m.Title == configuredRoleModel || m.Model == configuredRoleModel) {
					newModel = m
					break
				}
			}
		}

		// settings.model 是跨界面默认 chat 模型，能解析时优先于旧的 profile 记录。
		currentSelection := ""
		if role == "chat" && settingsDefaultModel != "" {
			for _, m := range roleModels("chat") {
				if m != nil && m.Title == settingsDefaultModel {
					currentSelection = settingsDefaultModel
					break
				}
			}
		}
		if currentSelection == "" {
			if selected, ok := currentForProfile[role]; ok && selected != nil {
				currentSelection = *selected
			}
		}

		if newModel == nil && currentSelection != "" {
			for _, m := range roleModels(role) {
				if m != nil && m.Title == currentSelection {
					newModel = m
					break
				}
			}
		}

		// commitMessage 是 opt-in 角色：没有显式选择时保持 null，让生成回退到 chat 模型。
		if newModel == nil && role != "commitMessage" && len(roleModels(role)) > 0 {
			newModel = roleModels(role)[0]
		}

		resolvedTitle := ""
		if newModel != nil {
			resolvedTitle = newModel.Title
		}
		if currentSelection != resolvedTitle {
			fellBack = true
		}

		// 目前仅 apply 检查配置状态。
		if role == "apply" && (newModel == nil || newModel.ConfigurationStatus != "valid") {
			continue
		}

		configCopy.SelectedModelByRole[role] = newModel
	}

	if fellBack {
		if allSelections == nil {
			allSelections = map[string]util.GlobalContextModelSelections{}
		}
		profileSelection := util.GlobalContextModelSelections{}
		for key, value := range configCopy.SelectedModelByRole {
			if value == nil {
				profileSelection[key] = nil
			} else {
				title := value.Title
				profileSelection[key] = &title
			}
		}
		allSelections[profileID] = profileSelection
		_ = globalContext.Update("selectedModelsByProfileId", allSelections)
	}

	return configCopy
}

func selectionsFromValue(value any) map[string]util.GlobalContextModelSelections {
	result := map[string]util.GlobalContextModelSelections{}
	if value == nil {
		return result
	}
	if typed, ok := value.(map[string]util.GlobalContextModelSelections); ok {
		return typed
	}
	raw, ok := value.(map[string]any)
	if !ok {
		return result
	}
	for profile, rawSelections := range raw {
		entryMap, ok := rawSelections.(map[string]any)
		if !ok {
			continue
		}
		selections := util.GlobalContextModelSelections{}
		for role, rawValue := range entryMap {
			if rawValue == nil {
				selections[role] = nil
				continue
			}
			if title, ok := rawValue.(string); ok {
				selections[role] = &title
			}
		}
		result[profile] = selections
	}
	return result
}
