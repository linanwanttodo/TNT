// 文件用途：advisor 模式设置与复审模型选择（session / model / agent / 角色默认）。
// 来源：core/advisor/advisorSelection.ts
package advisor

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/config"
)

// AdvisorMode 是复审模型的挑选方式：session / model / agent。
type AdvisorMode = string

// AdvisorModes 是合法的 advisor 模式列表。
var AdvisorModes = []AdvisorMode{"session", "model", "agent"}

// IsAdvisorMode 判断值是否为合法的 advisor 模式。
func IsAdvisorMode(value string) bool {
	for _, mode := range AdvisorModes {
		if mode == value {
			return true
		}
	}
	return false
}

// AdvisorSettings 是统一设置里的 advisor 配置段。
type AdvisorSettings struct {
	Mode  AdvisorMode `json:"mode,omitempty"`
	Model string      `json:"model,omitempty"`
}

// AdvisorSelectionSource 标明复审模型来自哪里。
type AdvisorSelectionSource = string

// AdvisorSelectionFallback 说明请求的模型为何未被采用。
type AdvisorSelectionFallback = string

// AdvisorSelection 是选定的复审模型及来源。
type AdvisorSelection struct {
	Model     *config.ModelConfig
	Source    AdvisorSelectionSource
	Separate  bool
	Fallback  AdvisorSelectionFallback
	Requested string
}

// AdvisorSelectionInput 是选择复审模型的输入。
type AdvisorSelectionInput struct {
	SessionModel     *config.ModelConfig
	ConfiguredModels []*config.ModelConfig
	Settings         *AdvisorSettings
	AgentModel       string
}

func normalized(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

// FindConfiguredModel 先按条目 Name 匹配，再按 Model id 匹配，均为大小写/空白不敏感。
func FindConfiguredModel(models []*config.ModelConfig, name string) *config.ModelConfig {
	wanted := normalized(name)
	if wanted == "" {
		return nil
	}
	entries := make([]*config.ModelConfig, 0, len(models))
	for _, entry := range models {
		if entry != nil {
			entries = append(entries, entry)
		}
	}
	for _, entry := range entries {
		if normalized(entry.Name) == wanted {
			return entry
		}
	}
	for _, entry := range entries {
		if normalized(entry.Model) == wanted {
			return entry
		}
	}
	return nil
}

// ConfiguredReviewerNames 按配置顺序列出可作为复审者的模型名；无 Name 时用 Model id，去重。
func ConfiguredReviewerNames(models []*config.ModelConfig) []string {
	names := make([]string, 0, len(models))
	seen := map[string]struct{}{}
	for _, entry := range models {
		if entry == nil {
			continue
		}
		name := entry.Name
		if name == "" {
			name = entry.Model
		}
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	return names
}

// SelectAdvisorModel 选出本次复审使用的模型和来源：默认角色模型 → 会话自审，模式细分。
func SelectAdvisorModel(input AdvisorSelectionInput) *AdvisorSelection {
	session := input.SessionModel
	models := input.ConfiguredModels
	mode := ""
	if input.Settings != nil {
		mode = input.Settings.Mode
	}

	pick := func(model *config.ModelConfig, source AdvisorSelectionSource, fallback, requested string) *AdvisorSelection {
		return &AdvisorSelection{
			Model:     model,
			Source:    source,
			Separate:  session == nil || !IsSameModel(model, session),
			Fallback:  fallback,
			Requested: requested,
		}
	}
	sessionPick := func(source AdvisorSelectionSource, fallback, requested string) *AdvisorSelection {
		if session == nil {
			return nil
		}
		return pick(session, source, fallback, requested)
	}

	if mode == "session" {
		return sessionPick("session", "", "")
	}

	if mode == "model" {
		requested := ""
		if input.Settings != nil {
			requested = strings.TrimSpace(input.Settings.Model)
		}
		if configured := FindConfiguredModel(models, requested); configured != nil {
			return pick(configured, "explicit", "", requested)
		}
		return sessionPick("session", "model-missing", requested)
	}

	if mode == "agent" {
		requested := strings.TrimSpace(input.AgentModel)
		if requested != "" {
			if chosen := FindConfiguredModel(models, requested); chosen != nil {
				return pick(chosen, "agent-picked", "", requested)
			}
			return sessionPick("session", "agent-model-missing", requested)
		}
		// 没有指定复审者时沿用默认选择。
	}

	if roleModel := FindAdvisorModel(models, AdvisorModelRole); roleModel != nil {
		return pick(roleModel, "configured-role", "", "")
	}
	return sessionPick("session", "", "")
}
