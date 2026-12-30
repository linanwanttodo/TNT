// 一次性迁移：把旧 config.json 中的全局字段搬到 sharedConfig（settings.json）。
// 来源：core/config/migrateSharedConfig.ts
package config

import (
	"fmt"
	"os"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MigrateJsonSharedConfig 从 config.json 中剔除已弃用的全局字段并写入 sharedConfig。
// 与 TS 一致：只写 sharedConfig，不重写 config.json；解析失败只打印错误。
func MigrateJsonSharedConfig(filepath string, ide core.IDE) {
	globalContext := &util.GlobalContext{}
	currentSharedConfig := globalContext.GetSharedConfig()

	config, err := resolveSerializedConfigMap(filepath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Migration: Failed to parse config.json: %v\n", err)
		return
	}
	shareConfigUpdates := util.SharedConfigSchema{}
	effected := false

	if value, ok := config["allowAnonymousTelemetry"]; ok {
		// safe merge for security: 只有当前不是 false 时才迁移
		if !boolEquals(currentSharedConfig, "allowAnonymousTelemetry", false) {
			shareConfigUpdates["allowAnonymousTelemetry"] = value
		}
		delete(config, "allowAnonymousTelemetry")
		effected = true
	}

	if value, ok := config["disableIndexing"]; ok {
		if !boolEquals(currentSharedConfig, "disableIndexing", true) {
			shareConfigUpdates["disableIndexing"] = value
		}
		delete(config, "disableIndexing")
		effected = true
	}

	if value, ok := config["disableSessionTitles"]; ok {
		if !boolEquals(currentSharedConfig, "disableSessionTitles", true) {
			shareConfigUpdates["disableSessionTitles"] = value
		}
		delete(config, "disableSessionTitles")
		effected = true
	}

	if rawAutocomplete, ok := config["tabAutocompleteOptions"]; ok {
		if tabAutocompleteOptions, isObject := rawAutocomplete.(map[string]any); isObject {
			migratedAutocomplete := copyAnyMap(tabAutocompleteOptions)
			if value, exists := migratedAutocomplete["useCache"]; exists {
				shareConfigUpdates["useAutocompleteCache"] = value
				delete(migratedAutocomplete, "useCache")
				effected = true
			}
			if value, exists := migratedAutocomplete["multilineCompletions"]; exists {
				shareConfigUpdates["useAutocompleteMultilineCompletions"] = value
				delete(migratedAutocomplete, "multilineCompletions")
				effected = true
			}
			if value, exists := migratedAutocomplete["disableInFiles"]; exists {
				if _, alreadySet := currentSharedConfig["disableAutocompleteInFiles"]; alreadySet {
					// safe merge for security
					shareConfigUpdates["disableAutocompleteInFiles"] = deduplicateStrings(value)
				}
				// TS 在 if/else 之后又无条件赋值为原值，这里保持同样结果。
				shareConfigUpdates["disableAutocompleteInFiles"] = value
				delete(migratedAutocomplete, "disableInFiles")
				effected = true
			}
			if len(migratedAutocomplete) > 0 {
				config["tabAutocompleteOptions"] = migratedAutocomplete
			} else {
				delete(config, "tabAutocompleteOptions")
			}
		} else {
			delete(config, "tabAutocompleteOptions")
		}
	}

	if rawExperimental, ok := config["experimental"]; ok {
		if experimental, isObject := rawExperimental.(map[string]any); isObject {
			migratedExperimental := copyAnyMap(experimental)
			if value, exists := migratedExperimental["useChromiumForDocsCrawling"]; exists {
				shareConfigUpdates["useChromiumForDocsCrawling"] = value
				delete(migratedExperimental, "useChromiumForDocsCrawling")
				effected = true
			}
			if value, exists := migratedExperimental["promptPath"]; exists {
				shareConfigUpdates["promptPath"] = value
				delete(migratedExperimental, "promptPath")
				effected = true
			}
			if value, exists := migratedExperimental["readResponseTTS"]; exists {
				shareConfigUpdates["readResponseTTS"] = value
				delete(migratedExperimental, "readResponseTTS")
				effected = true
			}
			if len(migratedExperimental) > 0 {
				config["experimental"] = migratedExperimental
			} else {
				delete(config, "experimental")
			}
		} else {
			delete(config, "experimental")
		}
	}

	if rawUI, ok := config["ui"]; ok {
		if ui, isObject := rawUI.(map[string]any); isObject {
			migratedUI := copyAnyMap(ui)
			if value, exists := migratedUI["codeBlockToolbarPosition"]; exists {
				shareConfigUpdates["codeBlockToolbarPosition"] = value
				delete(migratedUI, "codeBlockToolbarPosition")
				effected = true
			}
			if value, exists := migratedUI["fontSize"]; exists {
				shareConfigUpdates["fontSize"] = value
				delete(migratedUI, "fontSize")
				effected = true
			}
			if value, exists := migratedUI["codeWrap"]; exists {
				shareConfigUpdates["codeWrap"] = value
				delete(migratedUI, "codeWrap")
				effected = true
			}
			if value, exists := migratedUI["displayRawMarkdown"]; exists {
				shareConfigUpdates["displayRawMarkdown"] = value
				delete(migratedUI, "displayRawMarkdown")
				effected = true
			}
			if value, exists := migratedUI["showChatScrollbar"]; exists {
				shareConfigUpdates["showChatScrollbar"] = value
				delete(migratedUI, "showChatScrollbar")
				effected = true
			}
			// 远古参数：覆盖 disableSessionTitles
			if value, exists := migratedUI["getChatTitles"]; exists {
				if isFalse, ok := value.(bool); ok && !isFalse {
					shareConfigUpdates["disableSessionTitles"] = true
					delete(migratedUI, "getChatTitles")
					effected = true
				}
			}
			if len(migratedUI) > 0 {
				config["ui"] = migratedUI
			} else {
				delete(config, "ui")
			}
		} else {
			delete(config, "ui")
		}
	}

	if effected {
		_, _ = (&util.GlobalContext{}).UpdateSharedConfig(shareConfigUpdates)
	}
}

// boolEquals 判断 sharedConfig 中某键显式为期待值（只接受 bool）。
func boolEquals(m util.SharedConfigSchema, key string, expected bool) bool {
	value, ok := m[key]
	if !ok {
		return false
	}
	typed, ok := value.(bool)
	return ok && typed == expected
}

func copyAnyMap(source map[string]any) map[string]any {
	copied := make(map[string]any, len(source))
	for key, value := range source {
		copied[key] = value
	}
	return copied
}

func deduplicateStrings(value any) any {
	items, ok := value.([]any)
	if !ok {
		return value
	}
	seen := map[string]struct{}{}
	result := make([]any, 0, len(items))
	for _, item := range items {
		key := fmt.Sprint(item)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, item)
	}
	return result
}
