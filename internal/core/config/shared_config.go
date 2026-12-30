// 共享配置（sharedConfig）字段集合与合并到各形态配置的写回逻辑。
//
// 对应 TS 的 zod partial schema。为保持“未设置”与 false/0 的区别，Go 侧字段全部用指针。
// 损坏配置文件时的安全抢救只恢复 4 个安全相关字段（遥测/索引/会话标题/自动补全排除文件）。
//
// 来源：core/config/sharedConfig.ts
package config

import (
	"encoding/json"

	"github.com/linanwanttodo/TNT/internal/core"
)

// SharedConfigSchema 是 sharedConfig 的部分字段集合（全部可省略）。
type SharedConfigSchema struct {
	AllowAnonymousTelemetry             *bool     `json:"allowAnonymousTelemetry,omitempty"`
	DisableIndexing                     *bool     `json:"disableIndexing,omitempty"`
	DisableSessionTitles                *bool     `json:"disableSessionTitles,omitempty"`
	UseChromiumForDocsCrawling          *bool     `json:"useChromiumForDocsCrawling,omitempty"`
	ReadResponseTTS                     *bool     `json:"readResponseTTS,omitempty"`
	PromptPath                          *string   `json:"promptPath,omitempty"`
	UseCurrentFileAsContext             *bool     `json:"useCurrentFileAsContext,omitempty"`
	EnableExperimentalTools             *bool     `json:"enableExperimentalTools,omitempty"`
	CodeMode                            *bool     `json:"codeMode,omitempty"`
	OnlyUseSystemMessageTools           *bool     `json:"onlyUseSystemMessageTools,omitempty"`
	CodebaseToolCallingOnly             *bool     `json:"codebaseToolCallingOnly,omitempty"`
	EnableStaticContextualization       *bool     `json:"enableStaticContextualization,omitempty"`
	ShowSessionTabs                     *bool     `json:"showSessionTabs,omitempty"`
	CodeBlockToolbarPosition            *string   `json:"codeBlockToolbarPosition,omitempty"`
	FontSize                            *float64  `json:"fontSize,omitempty"`
	CodeWrap                            *bool     `json:"codeWrap,omitempty"`
	DisplayRawMarkdown                  *bool     `json:"displayRawMarkdown,omitempty"`
	ShowChatScrollbar                   *bool     `json:"showChatScrollbar,omitempty"`
	ContinueAfterToolRejection          *bool     `json:"continueAfterToolRejection,omitempty"`
	UseAutocompleteCache                *bool     `json:"useAutocompleteCache,omitempty"`
	UseAutocompleteMultilineCompletions *string   `json:"useAutocompleteMultilineCompletions,omitempty"`
	DisableAutocompleteInFiles          *[]string `json:"disableAutocompleteInFiles,omitempty"`
	ModelTimeout                        *float64  `json:"modelTimeout,omitempty"`
	DebounceDelay                       *float64  `json:"debounceDelay,omitempty"`
}

func parseSharedBoolField(source map[string]any, key string) *bool {
	if source == nil {
		return nil
	}
	value, ok := source[key]
	if !ok {
		return nil
	}
	if b, ok := value.(bool); ok {
		return &b
	}
	return nil
}

// SalvageSharedConfig 是损坏配置文件的抢救路径：只恢复安全相关的 4 个字段。
func SalvageSharedConfig(sharedConfig map[string]any) SharedConfigSchema {
	var salvaged SharedConfigSchema
	salvaged.AllowAnonymousTelemetry = parseSharedBoolField(sharedConfig, "allowAnonymousTelemetry")
	salvaged.DisableIndexing = parseSharedBoolField(sharedConfig, "disableIndexing")
	salvaged.DisableSessionTitles = parseSharedBoolField(sharedConfig, "disableSessionTitles")
	if sharedConfig != nil {
		if raw, ok := sharedConfig["disableAutocompleteInFiles"]; ok {
			if list, ok := toStringSlice(raw); ok {
				salvaged.DisableAutocompleteInFiles = &list
			}
		}
	}
	return salvaged
}

func toStringSlice(value any) ([]string, bool) {
	switch v := value.(type) {
	case []string:
		return append([]string(nil), v...), true
	case []any:
		out := make([]string, len(v))
		for i, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out[i] = s
		}
		return out, true
	}
	return nil, false
}

func parseOptionalBool(source map[string]any, key string) *bool {
	if source == nil {
		return nil
	}
	raw, ok := source[key]
	if !ok {
		return nil
	}
	if b, ok := raw.(bool); ok {
		return &b
	}
	return nil
}

func parseOptionalNumber(source map[string]any, key string) *float64 {
	if source == nil {
		return nil
	}
	raw, ok := source[key]
	if !ok {
		return nil
	}
	switch v := raw.(type) {
	case float64:
		return &v
	case int:
		f := float64(v)
		return &f
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return &f
		}
	}
	return nil
}

func parseOptionalString(source map[string]any, key string) *string {
	if source == nil {
		return nil
	}
	raw, ok := source[key]
	if !ok {
		return nil
	}
	if s, ok := raw.(string); ok {
		return &s
	}
	return nil
}

// SharedConfigFromMap 严格按 schema 类型解析 settings/globalContext 的 sharedConfig map；
// 类型不匹配的字段被丢弃（对应 zod 的字段级校验语义）。
func SharedConfigFromMap(source map[string]any) SharedConfigSchema {
	var out SharedConfigSchema
	out.AllowAnonymousTelemetry = parseOptionalBool(source, "allowAnonymousTelemetry")
	out.DisableIndexing = parseOptionalBool(source, "disableIndexing")
	out.DisableSessionTitles = parseOptionalBool(source, "disableSessionTitles")
	out.UseChromiumForDocsCrawling = parseOptionalBool(source, "useChromiumForDocsCrawling")
	out.ReadResponseTTS = parseOptionalBool(source, "readResponseTTS")
	out.PromptPath = parseOptionalString(source, "promptPath")
	out.UseCurrentFileAsContext = parseOptionalBool(source, "useCurrentFileAsContext")
	out.EnableExperimentalTools = parseOptionalBool(source, "enableExperimentalTools")
	out.CodeMode = parseOptionalBool(source, "codeMode")
	out.OnlyUseSystemMessageTools = parseOptionalBool(source, "onlyUseSystemMessageTools")
	out.CodebaseToolCallingOnly = parseOptionalBool(source, "codebaseToolCallingOnly")
	out.EnableStaticContextualization = parseOptionalBool(source, "enableStaticContextualization")
	out.ShowSessionTabs = parseOptionalBool(source, "showSessionTabs")
	if raw := parseOptionalString(source, "codeBlockToolbarPosition"); raw != nil && (*raw == "top" || *raw == "bottom") {
		out.CodeBlockToolbarPosition = raw
	}
	out.FontSize = parseOptionalNumber(source, "fontSize")
	out.CodeWrap = parseOptionalBool(source, "codeWrap")
	out.DisplayRawMarkdown = parseOptionalBool(source, "displayRawMarkdown")
	out.ShowChatScrollbar = parseOptionalBool(source, "showChatScrollbar")
	out.ContinueAfterToolRejection = parseOptionalBool(source, "continueAfterToolRejection")
	out.UseAutocompleteCache = parseOptionalBool(source, "useAutocompleteCache")
	if raw := parseOptionalString(source, "useAutocompleteMultilineCompletions"); raw != nil &&
		(*raw == "always" || *raw == "never" || *raw == "auto") {
		out.UseAutocompleteMultilineCompletions = raw
	}
	if source != nil {
		if raw, ok := source["disableAutocompleteInFiles"]; ok {
			if list, ok := toStringSlice(raw); ok {
				out.DisableAutocompleteInFiles = &list
			}
		}
	}
	out.ModelTimeout = parseOptionalNumber(source, "modelTimeout")
	out.DebounceDelay = parseOptionalNumber(source, "debounceDelay")
	return out
}

// ModifyAnyConfigWithSharedConfig 把共享配置覆盖到运行时配置（TntConfig）的副本上。
// TS 用泛型同时支持 4 种配置形态；Go 侧目前只有 TntConfig 消费该写回。
func ModifyAnyConfigWithSharedConfig(continueConfig *core.TntConfig, sharedConfig SharedConfigSchema) *core.TntConfig {
	if continueConfig == nil {
		return nil
	}
	configCopy := *continueConfig
	if continueConfig.TabAutocompleteOptions != nil {
		options := *continueConfig.TabAutocompleteOptions
		configCopy.TabAutocompleteOptions = &options
	} else {
		configCopy.TabAutocompleteOptions = &core.TabAutocompleteOptions{}
	}
	if sharedConfig.UseAutocompleteCache != nil {
		configCopy.TabAutocompleteOptions.UseCache = *sharedConfig.UseAutocompleteCache
	}
	if sharedConfig.UseAutocompleteMultilineCompletions != nil {
		configCopy.TabAutocompleteOptions.MultilineCompletions = *sharedConfig.UseAutocompleteMultilineCompletions
	}
	if sharedConfig.DisableAutocompleteInFiles != nil {
		configCopy.TabAutocompleteOptions.DisableInFiles = append([]string(nil), (*sharedConfig.DisableAutocompleteInFiles)...)
	}
	if sharedConfig.ModelTimeout != nil {
		configCopy.TabAutocompleteOptions.ModelTimeout = int(*sharedConfig.ModelTimeout)
	}
	if sharedConfig.DebounceDelay != nil {
		configCopy.TabAutocompleteOptions.DebounceDelay = int(*sharedConfig.DebounceDelay)
	}

	if continueConfig.UI != nil {
		ui := *continueConfig.UI
		configCopy.UI = &ui
	} else {
		configCopy.UI = &core.TntUIConfig{}
	}
	if sharedConfig.CodeBlockToolbarPosition != nil {
		configCopy.UI.CodeBlockToolbarPosition = *sharedConfig.CodeBlockToolbarPosition
	}
	if sharedConfig.FontSize != nil {
		configCopy.UI.FontSize = int(*sharedConfig.FontSize)
	}
	if sharedConfig.CodeWrap != nil {
		configCopy.UI.CodeWrap = *sharedConfig.CodeWrap
	}
	if sharedConfig.DisplayRawMarkdown != nil {
		configCopy.UI.DisplayRawMarkdown = *sharedConfig.DisplayRawMarkdown
	}
	if sharedConfig.ShowChatScrollbar != nil {
		configCopy.UI.ShowChatScrollbar = *sharedConfig.ShowChatScrollbar
	}
	if sharedConfig.AllowAnonymousTelemetry != nil {
		v := *sharedConfig.AllowAnonymousTelemetry
		configCopy.AllowAnonymousTelemetry = &v
	}
	if sharedConfig.DisableIndexing != nil {
		v := *sharedConfig.DisableIndexing
		configCopy.DisableIndexing = &v
	}
	if sharedConfig.DisableSessionTitles != nil {
		v := *sharedConfig.DisableSessionTitles
		configCopy.DisableSessionTitles = &v
	}
	if sharedConfig.ShowSessionTabs != nil {
		configCopy.UI.ShowSessionTabs = *sharedConfig.ShowSessionTabs
	}
	if sharedConfig.ContinueAfterToolRejection != nil {
		configCopy.UI.ContinueAfterToolRejection = *sharedConfig.ContinueAfterToolRejection
	}

	if continueConfig.Experimental != nil {
		experimental := *continueConfig.Experimental
		configCopy.Experimental = &experimental
	} else {
		configCopy.Experimental = &core.ExperimentalConfig{}
	}
	if sharedConfig.EnableExperimentalTools != nil {
		configCopy.Experimental.EnableExperimentalTools = *sharedConfig.EnableExperimentalTools
	}
	if sharedConfig.CodeMode != nil {
		configCopy.Experimental.CodeMode = *sharedConfig.CodeMode
	}
	if sharedConfig.PromptPath != nil {
		configCopy.Experimental.PromptPath = *sharedConfig.PromptPath
	}
	if sharedConfig.UseChromiumForDocsCrawling != nil {
		configCopy.Experimental.UseChromiumForDocsCrawling = *sharedConfig.UseChromiumForDocsCrawling
	}
	if sharedConfig.ReadResponseTTS != nil {
		configCopy.Experimental.ReadResponseTTS = *sharedConfig.ReadResponseTTS
	}
	if sharedConfig.UseCurrentFileAsContext != nil {
		configCopy.Experimental.UseCurrentFileAsContext = *sharedConfig.UseCurrentFileAsContext
	}
	if sharedConfig.OnlyUseSystemMessageTools != nil {
		configCopy.Experimental.OnlyUseSystemMessageTools = *sharedConfig.OnlyUseSystemMessageTools
	}
	if sharedConfig.CodebaseToolCallingOnly != nil {
		configCopy.Experimental.CodebaseToolCallingOnly = *sharedConfig.CodebaseToolCallingOnly
	}
	if sharedConfig.EnableStaticContextualization != nil {
		configCopy.Experimental.EnableStaticContextualization = *sharedConfig.EnableStaticContextualization
	}

	return &configCopy
}
