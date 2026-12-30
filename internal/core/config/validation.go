// SerializedTntConfig 的结构校验：模型、自动补全模型、斜杠命令、上下文提供者与布尔开关。
//
// 来源：core/config/validation.ts
package config

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// ConfigValidationError 是一条配置校验结果；Fatal 为 true 表示配置不可用。
type ConfigValidationError struct {
	Fatal   bool   `json:"fatal"`
	Message string `json:"message"`
}

// IsLikelyNonAutocompleteModel 判断模型名是否明显不是 tab 自动补全模型。
// 移植自 config-yaml 的 validation.ts（该模块属 batch 04，未落盘前先内联）。
func IsLikelyNonAutocompleteModel(modelName string) bool {
	name := strings.ToLower(modelName)
	if !strings.Contains(name, "mistral") && !strings.Contains(name, "instruct") {
		return false
	}
	return !strings.Contains(name, "deepseek") && !strings.Contains(name, "codestral") && !strings.Contains(name, "coder")
}

func tabAutocompleteModels(value any) []core.ModelDescription {
	switch v := value.(type) {
	case core.ModelDescription:
		return []core.ModelDescription{v}
	case []core.ModelDescription:
		return v
	case *core.ModelDescription:
		if v != nil {
			return []core.ModelDescription{*v}
		}
	case map[string]any:
		model, _ := v["model"].(string)
		return []core.ModelDescription{{Model: model}}
	case []any:
		var out []core.ModelDescription
		for _, item := range v {
			out = append(out, tabAutocompleteModels(item)...)
		}
		return out
	}
	return nil
}

// ValidateConfig 校验 SerializedTntConfig；无错误时返回 nil。
func ValidateConfig(config core.SerializedTntConfig) []ConfigValidationError {
	var errors []ConfigValidationError

	// 校验聊天模型
	if config.Models == nil {
		errors = append(errors, ConfigValidationError{Fatal: true, Message: "The 'models' field should be an array."})
	} else {
		for index, model := range config.Models {
			if strings.TrimSpace(model.Title) == "" {
				errors = append(errors, ConfigValidationError{
					Fatal:   true,
					Message: fmt.Sprintf("Model at index %d has an invalid or missing 'title'.", index),
				})
			}
			if model.Provider == "" {
				// TS 只检查 typeof provider === "string"；Go 零值空串视为未配置。
				errors = append(errors, ConfigValidationError{
					Fatal:   true,
					Message: fmt.Sprintf("Model at index %d has an invalid 'provider'.", index),
				})
			}
			if model.ContextLength > 0 && model.CompletionOptions != nil && model.CompletionOptions.MaxTokens != nil && *model.CompletionOptions.MaxTokens > 0 {
				maxTokens := *model.CompletionOptions.MaxTokens
				difference := model.ContextLength - maxTokens
				if difference < 1000 {
					errors = append(errors, ConfigValidationError{
						Fatal: false,
						Message: fmt.Sprintf(
							"Model \"%s\" has a contextLength of %d and a maxTokens of %d. This leaves only %d tokens for input context and will likely result in your inputs being truncated.",
							model.Title, model.ContextLength, maxTokens, difference,
						),
					})
				}
			}
		}
	}

	// 校验 tab 自动补全模型
	for _, modelDescription := range tabAutocompleteModels(config.TabAutocompleteModel) {
		if IsLikelyNonAutocompleteModel(modelDescription.Model) {
			errors = append(errors, ConfigValidationError{
				Fatal:   false,
				Message: fmt.Sprintf("%s is not trained for tab-autocomplete, and will result in low-quality suggestions.", modelDescription.Model),
			})
		}
	}

	// 校验 slashCommands
	for index, command := range config.SlashCommands {
		if strings.TrimSpace(command.Name) == "" {
			errors = append(errors, ConfigValidationError{
				Fatal:   true,
				Message: fmt.Sprintf("Slash command at index %d has an invalid or missing 'name'.", index),
			})
		}
		if command.Description == "" {
			errors = append(errors, ConfigValidationError{
				Fatal:   true,
				Message: fmt.Sprintf("Slash command at index %d has an invalid or missing 'description'.", index),
			})
		}
	}

	// 校验 contextProviders
	for index, provider := range config.ContextProviders {
		if strings.TrimSpace(provider.Name) == "" {
			errors = append(errors, ConfigValidationError{
				Fatal:   true,
				Message: fmt.Sprintf("Context provider at index %d has an invalid or missing 'name'.", index),
			})
		}
	}

	if len(errors) > 0 {
		return errors
	}
	return nil
}
