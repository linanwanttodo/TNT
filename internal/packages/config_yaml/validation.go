// 本文件校验 config.yaml 内容并产出可展示的致命/警告错误。
//
// 来源：packages/config-yaml/src/validation.ts
package config_yaml

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

// ConfigValidationError 是一条配置校验问题；Fatal 为 true 表示配置无法使用。
type ConfigValidationError struct {
	Fatal   bool
	Message string
	URI     *string
}

// ConfigResult 是配置加载结果（泛型与 TS 对应）。
type ConfigResult[T any] struct {
	Config                *T
	Errors                []ConfigValidationError
	ConfigLoadInterrupted bool
	ConfigName            *string
}

// IsLikelyNonAutocompleteModel 判断模型名是否更像通用 instruct 模型而非补全专用模型。
func IsLikelyNonAutocompleteModel(modelName string) bool {
	name := strings.ToLower(modelName)
	nonAutocompleteModels := []string{"mistral", "instruct"}
	matches := false
	for _, m := range nonAutocompleteModels {
		if strings.Contains(name, m) {
			matches = true
			break
		}
	}
	return matches &&
		!strings.Contains(name, "deepseek") &&
		!strings.Contains(name, "codestral") &&
		!strings.Contains(name, "coder")
}

func containsUnicode(s string) bool {
	for _, r := range s {
		if r > 0x7F {
			return true
		}
	}
	return false
}

func toMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}

func formatNumber(v float64) string {
	if v == float64(int64(v)) {
		return fmt.Sprintf("%d", int64(v))
	}
	return fmt.Sprintf("%g", v)
}

// ValidateConfigYaml 校验 config.yaml 结构并检查模型配置的已知问题。
func ValidateConfigYaml(config schemas.ConfigYaml) []ConfigValidationError {
	errors := []ConfigValidationError{}

	if _, err := schemas.ParseConfigYaml(config); err != nil {
		return []ConfigValidationError{{Fatal: true, Message: err.Error()}}
	}

	modelsRaw, _ := config["models"].([]any)
	for _, modelRaw := range modelsRaw {
		model := toMap(modelRaw)
		if model == nil {
			continue
		}
		// 引用块（uses）不在这里检查
		if _, hasUses := model["uses"]; hasUses {
			continue
		}

		modelName, _ := model["name"].(string)
		if modelName == "" {
			modelName, _ = model["model"].(string)
		}

		// 发给 LLM API 的请求头不应含非 ASCII 字符
		if apiKey, ok := model["apiKey"].(string); ok && containsUnicode(apiKey) {
			errors = append(errors, ConfigValidationError{
				Fatal:   true,
				Message: fmt.Sprintf(`Model "%s" has an API key containing unicode characters. API keys should only contain ASCII characters.`, modelName),
			})
		}

		if requestOptions := toMap(model["requestOptions"]); requestOptions != nil {
			if headers := toMap(requestOptions["headers"]); headers != nil {
				for key, valueRaw := range headers {
					value, isStr := valueRaw.(string)
					if !isStr {
						value = fmt.Sprint(valueRaw)
					}
					if containsUnicode(key) || containsUnicode(value) {
						errors = append(errors, ConfigValidationError{
							Fatal:   true,
							Message: fmt.Sprintf(`Model "%s" has a request header "%s" containing unicode characters. Request headers should only contain ASCII characters.`, modelName, key),
						})
					}
				}
			}
		}

		// maxTokens 不应太接近 contextLength
		var effectiveContextLength, effectiveMaxTokens float64
		hasContext := false
		hasMaxTokens := false
		if v, ok := toFloat(model["contextLength"]); ok {
			effectiveContextLength = v
			hasContext = true
		}
		if completion := toMap(model["defaultCompletionOptions"]); completion != nil {
			if !hasContext {
				if v, ok := toFloat(completion["contextLength"]); ok {
					effectiveContextLength = v
					hasContext = true
				}
			}
			if v, ok := toFloat(completion["maxTokens"]); ok {
				effectiveMaxTokens = v
				hasMaxTokens = true
			}
		}
		if hasContext && hasMaxTokens && effectiveContextLength != 0 && effectiveMaxTokens != 0 {
			difference := effectiveContextLength - effectiveMaxTokens
			if difference < 1000 {
				errors = append(errors, ConfigValidationError{
					Fatal: false,
					Message: fmt.Sprintf(`Model "%s" has a contextLength of %s and a maxTokens of %s. This leaves only %s tokens for input context and will likely result in your inputs being truncated.`,
						modelName, formatNumber(effectiveContextLength), formatNumber(effectiveMaxTokens), formatNumber(difference)),
				})
			}
		}

		if roles, ok := model["roles"].([]any); ok {
			hasAutocomplete := false
			for _, role := range roles {
				if s, ok := role.(string); ok && s == "autocomplete" {
					hasAutocomplete = true
					break
				}
			}
			if hasAutocomplete {
				modelID, _ := model["model"].(string)
				if IsLikelyNonAutocompleteModel(modelID) {
					errors = append(errors, ConfigValidationError{
						Fatal:   false,
						Message: fmt.Sprintf(`%s is not trained for tab-autocomplete, and will result in low-quality suggestions. See the docs to learn more about why: https://github.com/linanwanttodo/TNT/tree/main/docs/features/tab-autocomplete#i-want-better-completions-should-i-use-gpt-4`, modelID),
					})
				}
			}
		}
	}

	return errors
}
