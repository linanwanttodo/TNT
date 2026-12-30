// 统一设置 schema：逐字段降级校验，坏字段被丢弃并带 key 报告，未知 key 透传；
// project/local 层拒绝明文 apiKey。
//
// 来源：core/settings/schema.ts
package settings

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
)

// SettingsScope 是设置层作用域。
type SettingsScope string

const (
	ScopeUser    SettingsScope = "user"
	ScopeProject SettingsScope = "project"
	ScopeLocal   SettingsScope = "local"
)

// SettingsValidationError 是单字段校验错误。
type SettingsValidationError struct {
	Key     string `json:"key"`
	Message string `json:"message"`
}

const plaintextAPIKeyMessage = `plaintext apiKey is not allowed in project/local settings; use {"$env": "NAME"} or {"$secret": "name"}`

// asRecord 判断 v 是否为 JSON 对象（map）。
func asRecord(v any) (map[string]any, bool) {
	record, ok := v.(map[string]any)
	if !ok || record == nil {
		return nil, false
	}
	return record, true
}

func cloneMap(source map[string]any) map[string]any {
	out := make(map[string]any, len(source))
	for key, value := range source {
		out[key] = value
	}
	return out
}

func asNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func anySlice(value any) []any {
	list, _ := anySliceOK(value)
	return list
}

func anySliceOK(value any) ([]any, bool) {
	switch list := value.(type) {
	case []any:
		return list, true
	case []string:
		out := make([]any, len(list))
		for i, entry := range list {
			out[i] = entry
		}
		return out, true
	case []map[string]any:
		out := make([]any, len(list))
		for i, entry := range list {
			out[i] = entry
		}
		return out, true
	default:
		return nil, false
	}
}

func stringSliceAny(list []string) []any {
	out := make([]any, len(list))
	for i, entry := range list {
		out[i] = entry
	}
	return out
}

func isStringArray(value any) bool {
	list, ok := anySliceOK(value)
	if !ok {
		return false
	}
	for _, entry := range list {
		if _, ok := entry.(string); !ok {
			return false
		}
	}
	return true
}

// --- 基础校验器：返回空串表示通过 ---

func validateString(value any) string {
	if _, ok := value.(string); ok {
		return ""
	}
	return "expected string"
}

func validateBool(value any) string {
	if _, ok := value.(bool); ok {
		return ""
	}
	return "expected boolean"
}

func validateFiniteNumber(value any) string {
	number, ok := asNumber(value)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
		return "expected number"
	}
	return ""
}

func validateEnum(options []string) func(any) string {
	return func(value any) string {
		text, ok := value.(string)
		if !ok {
			return fmt.Sprintf("expected one of %s", strings.Join(options, ", "))
		}
		for _, option := range options {
			if option == text {
				return ""
			}
		}
		return fmt.Sprintf("expected one of %s", strings.Join(options, ", "))
	}
}

func isSecretRef(value any) bool {
	record, ok := asRecord(value)
	if !ok {
		return false
	}
	_, hasEnv := record["$env"]
	_, hasSecret := record["$secret"]
	return hasEnv || hasSecret
}

func validateSecretRef(value any) string {
	record, ok := asRecord(value)
	if !ok {
		return "expected object"
	}
	if raw, exists := record["$env"]; exists {
		if text, ok := raw.(string); ok && len(text) > 0 {
			return ""
		}
	}
	if raw, exists := record["$secret"]; exists {
		if text, ok := raw.(string); ok && len(text) > 0 {
			return ""
		}
	}
	return "expected {$env: string} or {$secret: string}"
}

func validateAPIKey(value any) string {
	if _, ok := value.(string); ok {
		return ""
	}
	return validateSecretRef(value)
}

func validateModelContextLength(value any) string {
	number, ok := asNumber(value)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) || number != math.Trunc(number) || number <= 0 || number > 10_000_000 {
		return "must be an integer between 1 and 10000000 tokens"
	}
	return ""
}

var cacheTTLPattern = regexp.MustCompile(`(?i)^(\d+(?:\.\d+)?)\s*(ms|s|m|h|d)?$`)
var cacheTTLUnitPattern = regexp.MustCompile(`(?i)\s*(ms|s|m|h|d)?$`)

func validateCacheTTL(value any) string {
	text, ok := value.(string)
	if !ok {
		return "must be a positive duration such as 5m or 1h"
	}
	trimmed := strings.TrimSpace(text)
	if !cacheTTLPattern.MatchString(trimmed) {
		return "must be a positive duration such as 5m or 1h"
	}
	numeric := cacheTTLUnitPattern.ReplaceAllString(trimmed, "")
	var amount float64
	if _, err := fmt.Sscanf(numeric, "%g", &amount); err != nil || amount <= 0 {
		return "must be a positive duration such as 5m or 1h"
	}
	return ""
}

func filterStringEntries(value any) []string {
	switch list := value.(type) {
	case []any:
		out := []string{}
		for _, entry := range list {
			if text, ok := entry.(string); ok {
				out = append(out, text)
			}
		}
		return out
	case []string:
		return append([]string(nil), list...)
	default:
		return []string{}
	}
}

func stringListToAny(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

// ValidateSettingsLayer 校验一层原始设置。
func ValidateSettingsLayer(raw any, scope SettingsScope) (map[string]any, []SettingsValidationError) {
	errors := []SettingsValidationError{}
	record, ok := asRecord(raw)
	if !ok {
		if raw == nil {
			return map[string]any{}, errors
		}
		errors = append(errors, SettingsValidationError{Key: "", Message: "settings root must be an object"})
		return map[string]any{}, errors
	}
	settings := cloneMap(record)

	check := func(key string, message string) bool {
		if message == "" {
			return true
		}
		errors = append(errors, SettingsValidationError{Key: key, Message: message})
		return false
	}

	checkObject := func(key string, fields map[string]func(any) string) {
		value, exists := settings[key]
		if !exists || value == nil {
			return
		}
		record, isMap := asRecord(value)
		if !isMap {
			errors = append(errors, SettingsValidationError{Key: key, Message: "must be an object"})
			delete(settings, key)
			return
		}
		cleaned := cloneMap(record)
		for field, validator := range fields {
			fieldValue, exists := cleaned[field]
			if !exists || fieldValue == nil {
				continue
			}
			if !check(key+"."+field, validator(fieldValue)) {
				delete(cleaned, field)
			}
		}
		settings[key] = cleaned
	}

	checkScalar := func(key string, validator func(any) string) {
		value, exists := settings[key]
		if !exists || value == nil {
			return
		}
		if !check(key, validator(value)) {
			delete(settings, key)
		}
	}

	// 字符串数组逐项降级，绝不整表删除（audit #15）。
	sanitizeStringArray := func(key string, value any) ([]any, bool) {
		if text, ok := value.(string); ok {
			errors = append(errors, SettingsValidationError{Key: key, Message: "must be an array of strings; coerced the single string"})
			return []any{text}, true
		}
		list, isList := anySliceOK(value)
		if !isList {
			errors = append(errors, SettingsValidationError{Key: key, Message: "must be an array of strings"})
			return nil, false
		}
		cleaned := []any{}
		for index, entry := range list {
			if text, ok := entry.(string); ok {
				cleaned = append(cleaned, text)
			} else {
				errors = append(errors, SettingsValidationError{
					Key:     fmt.Sprintf("%s[%d]", key, index),
					Message: "must be a string; entry dropped, other entries kept",
				})
			}
		}
		return cleaned, true
	}

	checkObjectWithStringArrays := func(key string, fields map[string]func(any) string, stringArrayFields []string) {
		value, exists := settings[key]
		if !exists || value == nil {
			return
		}
		record, isMap := asRecord(value)
		if !isMap {
			errors = append(errors, SettingsValidationError{Key: key, Message: "must be an object"})
			delete(settings, key)
			return
		}
		cleaned := cloneMap(record)
		for _, field := range stringArrayFields {
			fieldValue, exists := cleaned[field]
			if !exists || fieldValue == nil {
				continue
			}
			sanitized, ok := sanitizeStringArray(key+"."+field, fieldValue)
			if !ok {
				delete(cleaned, field)
			} else {
				cleaned[field] = sanitized
			}
		}
		for field, validator := range fields {
			fieldValue, exists := cleaned[field]
			if !exists || fieldValue == nil {
				continue
			}
			if !check(key+"."+field, validator(fieldValue)) {
				delete(cleaned, field)
			}
		}
		settings[key] = cleaned
	}

	// --- models -------------------------------------------------------------
	if value, exists := settings["models"]; exists && value != nil {
		if list, isList := anySliceOK(value); !isList {
			errors = append(errors, SettingsValidationError{Key: "models", Message: "must be an array"})
			delete(settings, "models")
		} else {
			models := make([]any, 0, len(list))
			for index, entry := range list {
				entryMap, ok := asRecord(entry)
				name, nameOK := "", false
				if ok {
					name, nameOK = entryMap["name"].(string)
				}
				if !ok || !nameOK || name == "" {
					errors = append(errors, SettingsValidationError{
						Key:     fmt.Sprintf("models[%d]", index),
						Message: "model entry must be an object with a string name",
					})
					continue
				}
				model := cloneMap(entryMap)
				label := fmt.Sprintf("models[%s]", name)
				fields := map[string]func(any) string{
					"provider":          validateString,
					"model":             validateString,
					"apiBase":           validateString,
					"apiKey":            validateAPIKey,
					"contextLength":     validateModelContextLength,
					"capabilities":      validateRecordField,
					"completionOptions": validateRecordField,
					"requestOptions":    validateRecordField,
					"chatOptions":       validateRecordField,
				}
				for field, validator := range fields {
					fieldValue, exists := model[field]
					if !exists || fieldValue == nil {
						continue
					}
					if !check(label+"."+field, validator(fieldValue)) {
						delete(model, field)
					}
				}
				if roles, exists := model["roles"]; exists && roles != nil {
					sanitized, ok := sanitizeStringArray(label+".roles", roles)
					if !ok {
						delete(model, "roles")
					} else {
						model["roles"] = sanitized
					}
				}
				if scope != ScopeUser {
					if _, isPlain := model["apiKey"].(string); isPlain {
						errors = append(errors, SettingsValidationError{Key: label + ".apiKey", Message: plaintextAPIKeyMessage})
						delete(model, "apiKey")
					}
				}
				models = append(models, model)
			}
			settings["models"] = models
		}
	}

	// --- providers ----------------------------------------------------------
	if value, exists := settings["providers"]; exists && value != nil {
		record, ok := asRecord(value)
		if !ok {
			errors = append(errors, SettingsValidationError{Key: "providers", Message: "must be an object"})
			delete(settings, "providers")
		} else {
			providers := map[string]any{}
			for name, entry := range record {
				entryMap, ok := asRecord(entry)
				if !ok {
					errors = append(errors, SettingsValidationError{Key: "providers." + name, Message: "must be an object"})
					continue
				}
				provider := cloneMap(entryMap)
				if apiBase, exists := provider["apiBase"]; exists && apiBase != nil {
					if !check("providers."+name+".apiBase", validateString(apiBase)) {
						delete(provider, "apiBase")
					}
				}
				if apiKey, exists := provider["apiKey"]; exists && apiKey != nil {
					if !check("providers."+name+".apiKey", validateAPIKey(apiKey)) {
						delete(provider, "apiKey")
					}
				}
				if scope != ScopeUser {
					if _, isPlain := provider["apiKey"].(string); isPlain {
						errors = append(errors, SettingsValidationError{Key: "providers." + name + ".apiKey", Message: plaintextAPIKeyMessage})
						delete(provider, "apiKey")
					}
				}
				providers[name] = provider
			}
			settings["providers"] = providers
		}
	}

	// --- 标量字段 -------------------------------------------------------------
	checkScalar("model", validateString)
	checkScalar("language", validateString)
	checkScalar("locale", validateString)
	checkScalar("outputStyle", validateString)
	checkScalar("reasoningEffort", validateString)
	checkScalar("defaultMode", validateString)
	checkScalar("disableAllHooks", validateBool)
	checkScalar("codeMode", validateBool)
	checkScalar("userBrief", validateBool)
	if notify, exists := settings["notify"]; exists && notify != nil {
		if sanitized, ok := sanitizeStringArray("notify", notify); ok {
			settings["notify"] = sanitized
		} else {
			delete(settings, "notify")
		}
	}

	// --- string / boolean 记录 ------------------------------------------------
	checkStringRecord := func(key string) {
		value, exists := settings[key]
		if !exists || value == nil {
			return
		}
		record, ok := asRecord(value)
		if !ok {
			errors = append(errors, SettingsValidationError{Key: key, Message: "must be an object"})
			delete(settings, key)
			return
		}
		cleaned := map[string]any{}
		for name, entry := range record {
			if text, ok := entry.(string); ok {
				cleaned[name] = text
			} else {
				errors = append(errors, SettingsValidationError{Key: key + "." + name, Message: "must be a string"})
			}
		}
		settings[key] = cleaned
	}
	checkStringRecord("modelRoles")
	checkStringRecord("env")

	checkBooleanRecord := func(key string) {
		value, exists := settings[key]
		if !exists || value == nil {
			return
		}
		if list, isList := anySliceOK(value); isList {
			converted := map[string]any{}
			for _, entry := range list {
				if text, ok := entry.(string); ok {
					converted[text] = true
				} else {
					errors = append(errors, SettingsValidationError{Key: key, Message: "array entries must be strings"})
				}
			}
			settings[key] = converted
			return
		}
		record, ok := asRecord(value)
		if !ok {
			errors = append(errors, SettingsValidationError{Key: key, Message: "must be an object"})
			delete(settings, key)
			return
		}
		cleaned := map[string]any{}
		for name, entry := range record {
			if flag, ok := entry.(bool); ok {
				cleaned[name] = flag
			} else {
				errors = append(errors, SettingsValidationError{Key: key + "." + name, Message: "must be a boolean"})
			}
		}
		settings[key] = cleaned
	}
	checkBooleanRecord("enabledPlugins")
	checkBooleanRecord("enabledMcpServers")

	// --- hooks ---------------------------------------------------------------
	if value, exists := settings["hooks"]; exists && value != nil {
		record, ok := asRecord(value)
		if !ok {
			errors = append(errors, SettingsValidationError{Key: "hooks", Message: "must be an object"})
			delete(settings, "hooks")
		} else {
			hooks := map[string]any{}
			for event, entries := range record {
				if list, isList := anySliceOK(entries); isList {
					hooks[event] = list
				} else {
					errors = append(errors, SettingsValidationError{Key: "hooks." + event, Message: "must be an array"})
				}
			}
			settings["hooks"] = hooks
		}
	}

	// --- 嵌套对象字段 ----------------------------------------------------------
	checkObjectWithStringArrays("permissions", map[string]func(any) string{"defaultMode": validateString}, []string{"allow", "ask", "deny", "additionalDirectories"})
	checkObject("team", map[string]func(any) string{"autoConvoke": validateBool})
	checkObject("advisor", map[string]func(any) string{
		"mode":  validateEnum([]string{"session", "model", "agent"}),
		"model": validateString,
	})
	checkObject("memory", map[string]func(any) string{"enabled": validateBool})
	checkObjectWithStringArrays("tools", map[string]func(any) string{}, []string{"disabled", "alwaysAllow"})
	checkObjectWithStringArrays("commands", map[string]func(any) string{}, []string{"disabled"})
	checkObjectWithStringArrays("skills", map[string]func(any) string{}, []string{"disabled"})
	checkObject("ui", map[string]func(any) string{
		"theme":               validateString,
		"fontSize":            validateNumber,
		"codeWrap":            validateBool,
		"submitWithCtrlEnter": validateBool,
		"usageSummary":        validateString,
		"newMessages":         validateString,
		"queuedMessages":      validateString,
		"showSessionTabs":     validateBool,
	})
	checkObject("autocomplete", map[string]func(any) string{
		"enabled":   validateBool,
		"multiline": validateBoolOrString,
		"timeout":   validateNumber,
		"debounce":  validateNumber,
	})
	checkObject("indexing", map[string]func(any) string{"enabled": validateBool})
	checkObject("telemetry", map[string]func(any) string{"enabled": validateBool})

	// --- context：仅保留已知字段 -------------------------------------------------
	if value, exists := settings["context"]; exists && value != nil {
		record, ok := asRecord(value)
		if !ok {
			errors = append(errors, SettingsValidationError{Key: "context", Message: "must be an object"})
			delete(settings, "context")
		} else {
			contextFields := map[string]func(any) string{
				"cacheRetention":       validateEnum([]string{"short", "long", "none"}),
				"cacheTtl":             validateCacheTTL,
				"cacheTtlMs":           validateFiniteNumber,
				"compactRatio":         validateFiniteNumber,
				"retainRatio":          validateFiniteNumber,
				"compactCeilingTokens": validateFiniteNumber,
				"retainCeilingTokens":  validateFiniteNumber,
				"keepRecentTokens":     validateFiniteNumber,
				"reserveTokens":        validateFiniteNumber,
				"reserveOutputTokens":  validateFiniteNumber,
				"outputHeadroomTokens": validateFiniteNumber,
				"contextWindow":        validateContextWindowSchema,
				"defaultContextLength": validateFiniteNumber,
				"ollamaContextLength":  validateFiniteNumber,
				"prepareRatio":         validateFiniteNumber,
				"prepareTimeoutMs":     validateFiniteNumber,
			}
			cleaned := map[string]any{}
			for field, validator := range contextFields {
				fieldValue, exists := record[field]
				if !exists || fieldValue == nil {
					continue
				}
				if check("context."+field, validator(fieldValue)) {
					cleaned[field] = fieldValue
				}
			}
			settings["context"] = cleaned
		}
	}

	// --- subagents -----------------------------------------------------------
	if value, exists := settings["subagents"]; exists && value != nil {
		record, ok := asRecord(value)
		if !ok {
			errors = append(errors, SettingsValidationError{Key: "subagents", Message: "must be an object"})
			delete(settings, "subagents")
		} else {
			subagents := map[string]any{}
			for name, entry := range record {
				entryMap, ok := asRecord(entry)
				if !ok {
					errors = append(errors, SettingsValidationError{Key: "subagents." + name, Message: "must be an object"})
					continue
				}
				cleaned := cloneMap(entryMap)
				if enabled, exists := cleaned["enabled"]; exists && enabled != nil {
					if !check("subagents."+name+".enabled", validateBool(enabled)) {
						delete(cleaned, "enabled")
					}
				}
				if model, exists := cleaned["model"]; exists && model != nil {
					if !check("subagents."+name+".model", validateString(model)) {
						delete(cleaned, "model")
					}
				}
				subagents[name] = cleaned
			}
			settings["subagents"] = subagents
		}
	}

	return settings, errors
}

func validateNumber(value any) string {
	if _, ok := asNumber(value); !ok {
		return "expected number"
	}
	return ""
}

func validateBoolOrString(value any) string {
	if _, ok := value.(bool); ok {
		return ""
	}
	if _, ok := value.(string); ok {
		return ""
	}
	return "expected boolean or string"
}

func validateRecordField(value any) string {
	if _, ok := asRecord(value); ok {
		return ""
	}
	return "expected object"
}

func validateContextWindowSchema(value any) string {
	return ContextWindowValueError(value)
}
