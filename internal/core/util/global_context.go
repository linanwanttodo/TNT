// 全局上下文持久化：读写 ~/.tnt/index/globalContext.json 与 settings.json 中的
// sharedConfig 适配层。
//
// 审计约束：损坏的现有文件永不删除或覆盖（audit #15/#20）——update 直接报错，
// 原始字节留给用户手工修复；旧版“抢救后重建”的路径会因一个 JSON 笔误丢掉其它所有键
// （包括 MCP OAuth 令牌）。读取时同样不删除损坏文件，只按需抢救安全敏感值。
//
// 来源：core/util/GlobalContext.ts
package util

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/linanwanttodo/TNT/internal/core"
)

// SharedConfigSchema 是 sharedConfig 的部分字段集合（与 config/sharedConfig.ts 的
// zod schema 字段一致，全部可省略）。
// shortcut: 暂以 map 表示部分对象，待 batch 03 的 internal/core/config/shared_config.go
// 落盘后改为引用 config.SharedConfigSchema。
type SharedConfigSchema map[string]any

// GlobalContextModelSelections 是某个 profile 下各角色的模型选择；value 为 nil 表示显式未选。
type GlobalContextModelSelections map[string]*string

// MCPOAuthEntry 是一个 MCP 服务器的 OAuth 存储项。
type MCPOAuthEntry struct {
	ClientInformation map[string]any `json:"clientInformation,omitempty"`
	Tokens            map[string]any `json:"tokens,omitempty"`
	CodeVerifier      string         `json:"codeVerifier,omitempty"`
}

// GlobalContextType 是 globalContext.json 的完整结构。
type GlobalContextType struct {
	LastSelectedProfileForWorkspace     map[string]*string                      `json:"lastSelectedProfileForWorkspace"`
	SelectedModelsByProfileID           map[string]GlobalContextModelSelections `json:"selectedModelsByProfileId"`
	CLISelectedModel                    *string                                 `json:"cliSelectedModel,omitempty"`
	SharedConfig                        SharedConfigSchema                      `json:"sharedConfig"`
	ShownDeprecatedProviderWarnings     map[string]bool                         `json:"shownDeprecatedProviderWarnings"`
	MCPOAuthStorage                     map[string]MCPOAuthEntry                `json:"mcpOauthStorage"`
	FailedDocs                          []core.SiteIndexingConfig               `json:"failedDocs"`
	IndexingPaused                      bool                                    `json:"indexingPaused"`
	HasAlreadyCreatedAPromptFile        bool                                    `json:"hasAlreadyCreatedAPromptFile"`
	HasShownUnsupportedPlatformWarning  bool                                    `json:"hasShownUnsupportedPlatformWarning"`
	ShowConfigUpdateToast               bool                                    `json:"showConfigUpdateToast"`
	IsSupportedLanceDbCPUTargetForLinux bool                                    `json:"isSupportedLanceDbCpuTargetForLinux"`
	AutoUpdateCLI                       bool                                    `json:"autoUpdateCli"`
}

// GlobalContext 是持久化全局状态的门面。
type GlobalContext struct{}

var (
	globalContextWarn  = func(message string) { fmt.Fprintln(os.Stderr, message) }
	globalContextError = func(message string) { fmt.Fprintln(os.Stderr, message) }
)

// Update 读-改-写一个键。现有文件损坏时返回错误且不写任何内容。
func (g *GlobalContext) Update(key string, value any) error {
	filePath := inlineGlobalContextFilePath()
	if _, err := os.Stat(filePath); errors.Is(err, os.ErrNotExist) {
		encoded, err := json.MarshalIndent(map[string]any{key: value}, "", "  ")
		if err != nil {
			return err
		}
		return WriteFileAtomically(filePath, string(encoded))
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		return err
	}
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return fmt.Errorf(
			"Refusing to overwrite malformed global context file %s: %v. Fix or remove the file manually; no values were written.",
			filePath, err,
		)
	}
	object, ok := parsed.(map[string]any)
	if !ok {
		return fmt.Errorf(
			"Refusing to overwrite malformed global context file %s: root is not an object. Fix or remove the file manually; no values were written.",
			filePath,
		)
	}
	object[key] = value
	encoded, err := json.MarshalIndent(object, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomically(filePath, string(encoded))
}

// Get 读取一个键；文件不存在、解析失败或键不存在时返回 (nil, false)。
func (g *GlobalContext) Get(key string) (any, bool) {
	filePath := inlineGlobalContextFilePath()
	if _, err := os.Stat(filePath); err != nil {
		return nil, false
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, false
	}
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		// 读取时永不删除损坏文件：它可能还存有用户能手工修复的 OAuth 令牌/选择。
		globalContextWarn(fmt.Sprintf("Error parsing global context (file preserved, not deleted): %v", err))
		if key == "sharedConfig" {
			// 隐私保险丝：只读抢救 sharedConfig，避免别处的 JSON 笔误把
			// allowAnonymousTelemetry=false 悄悄重置为默认值。
			if salvaged, ok := salvageSharedConfigFromCorrupt(string(data)); ok {
				return salvaged, true
			}
		}
		return nil, false
	}
	if object, ok := parsed.(map[string]any); ok {
		if value, exists := object[key]; exists {
			return value, true
		}
	}
	return nil, false
}

var corruptSharedConfigRe = regexp.MustCompile(`"sharedConfig"\s*:\s*({[^}]*})`)

// salvageSharedConfigFromCorrupt 在损坏文件里用正则找出 sharedConfig 对象并抢救安全字段。
// 返回普通 map 让 Get 的调用方（以及 GetSharedConfig 的类型断言）拿到标准 map。
func salvageSharedConfigFromCorrupt(data string) (map[string]any, bool) {
	match := corruptSharedConfigRe.FindStringSubmatch(data)
	if match == nil {
		return nil, false
	}
	var raw any
	if err := json.Unmarshal([]byte(match[1]), &raw); err != nil {
		return nil, false
	}
	object, ok := raw.(map[string]any)
	if !ok {
		return nil, false
	}
	salvaged := salvageSharedConfigInline(object)
	if len(salvaged) == 0 {
		return nil, false
	}
	return map[string]any(salvaged), true
}

// settingsFilePath 返回统一设置文件路径。
func (g *GlobalContext) settingsFilePath() string {
	return filepath.Join(inlineTntGlobalPath(), "settings.json")
}

// readUserSettings 读取 settings.json：缺失返回空 map（ok=true），
// 格式损坏或根不是对象返回 ok=false，写入方据此拒绝覆盖。
func (g *GlobalContext) readUserSettings() (map[string]any, bool) {
	raw, err := os.ReadFile(g.settingsFilePath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]any{}, true
		}
		return nil, false
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, false
	}
	object, ok := parsed.(map[string]any)
	if !ok {
		return nil, false
	}
	return object, true
}

func nestedMap(root map[string]any, key string) map[string]any {
	if root == nil {
		return nil
	}
	value, _ := root[key].(map[string]any)
	return value
}

// GetSharedConfig 从统一 settings.json 读取 sharedConfig 视图；
// 缺失的值按只读方式从旧 globalContext.sharedConfig 抢救。settings 的值始终优先。
func (g *GlobalContext) GetSharedConfig() SharedConfigSchema {
	settings, ok := g.readUserSettings()
	if !ok {
		settings = map[string]any{}
	}
	ui := nestedMap(settings, "ui")
	autocomplete := nestedMap(settings, "autocomplete")
	indexing := nestedMap(settings, "indexing")
	telemetry := nestedMap(settings, "telemetry")

	shared := map[string]any{}
	copyKey := func(source map[string]any, sourceKey, targetKey string) {
		if source == nil {
			return
		}
		if value, exists := source[sourceKey]; exists && value != nil {
			shared[targetKey] = value
		}
	}
	copyKey(ui, "fontSize", "fontSize")
	copyKey(ui, "codeWrap", "codeWrap")
	copyKey(ui, "showSessionTabs", "showSessionTabs")
	copyKey(ui, "codeBlockToolbarPosition", "codeBlockToolbarPosition")
	copyKey(ui, "displayRawMarkdown", "displayRawMarkdown")
	copyKey(ui, "showChatScrollbar", "showChatScrollbar")
	copyKey(ui, "continueAfterToolRejection", "continueAfterToolRejection")
	copyKey(ui, "disableSessionTitles", "disableSessionTitles")
	copyKey(autocomplete, "useCache", "useAutocompleteCache")
	copyKey(autocomplete, "multiline", "useAutocompleteMultilineCompletions")
	copyKey(autocomplete, "disableInFiles", "disableAutocompleteInFiles")
	copyKey(autocomplete, "timeout", "modelTimeout")
	copyKey(autocomplete, "debounce", "debounceDelay")
	if indexing != nil {
		if enabled, isBool := indexing["enabled"].(bool); isBool {
			shared["disableIndexing"] = !enabled
		}
	}
	copyKey(telemetry, "enabled", "allowAnonymousTelemetry")

	// 隐私保险丝：统一 settings 没带值（哪怕旧文件已损坏）时从旧 sharedConfig 只读抢救。
	if legacyValue, exists := g.Get("sharedConfig"); exists {
		if legacy, isMap := legacyValue.(map[string]any); isMap {
			for key, value := range salvageSharedConfigInline(legacy) {
				if _, already := shared[key]; !already && value != nil {
					shared[key] = value
				}
			}
		}
	}

	if parsed, valid := parseSharedConfigInline(shared); valid {
		return parsed
	}
	return salvageSharedConfigInline(shared)
}

// UpdateSharedConfig 把修改写回 settings.json 的 ui/autocomplete/indexing/telemetry 段。
func (g *GlobalContext) UpdateSharedConfig(newValues SharedConfigSchema) (SharedConfigSchema, error) {
	settings, ok := g.readUserSettings()
	if !ok {
		globalContextError(fmt.Sprintf("Refusing to overwrite malformed settings file: %s", g.settingsFilePath()))
		return g.GetSharedConfig(), nil
	}

	ui := map[string]any{}
	for key, value := range nestedMap(settings, "ui") {
		ui[key] = value
	}
	autocomplete := map[string]any{}
	for key, value := range nestedMap(settings, "autocomplete") {
		autocomplete[key] = value
	}

	uiKeys := []string{
		"fontSize", "codeWrap", "showSessionTabs", "codeBlockToolbarPosition",
		"displayRawMarkdown", "showChatScrollbar", "continueAfterToolRejection",
		"disableSessionTitles",
	}
	for _, key := range uiKeys {
		if value, exists := newValues[key]; exists && value != nil {
			ui[key] = value
		}
	}
	copyIfPresent := func(sourceKey, targetKey string, target map[string]any) {
		if value, exists := newValues[sourceKey]; exists && value != nil {
			target[targetKey] = value
		}
	}
	copyIfPresent("useAutocompleteCache", "useCache", autocomplete)
	copyIfPresent("useAutocompleteMultilineCompletions", "multiline", autocomplete)
	copyIfPresent("disableAutocompleteInFiles", "disableInFiles", autocomplete)
	copyIfPresent("modelTimeout", "timeout", autocomplete)
	copyIfPresent("debounceDelay", "debounce", autocomplete)

	if len(ui) > 0 {
		settings["ui"] = ui
	}
	if len(autocomplete) > 0 {
		settings["autocomplete"] = autocomplete
	}
	if value, isBool := newValues["disableIndexing"].(bool); isBool {
		indexing := map[string]any{}
		for key, existing := range nestedMap(settings, "indexing") {
			indexing[key] = existing
		}
		indexing["enabled"] = !value
		settings["indexing"] = indexing
	}
	if value, isBool := newValues["allowAnonymousTelemetry"].(bool); isBool {
		telemetry := map[string]any{}
		for key, existing := range nestedMap(settings, "telemetry") {
			telemetry[key] = existing
		}
		telemetry["enabled"] = value
		settings["telemetry"] = telemetry
	}

	settingsPath := g.settingsFilePath()
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		return g.GetSharedConfig(), err
	}
	encoded, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return g.GetSharedConfig(), err
	}
	if err := WriteFileAtomically(settingsPath, string(encoded)+"\n"); err != nil {
		return g.GetSharedConfig(), err
	}
	return g.GetSharedConfig(), nil
}

// UpdateSelectedModel 更新某 profile 下某角色的模型选择并返回该 profile 的新选择集。
func (g *GlobalContext) UpdateSelectedModel(profileID, role string, title *string) (GlobalContextModelSelections, error) {
	currentSelections := map[string]GlobalContextModelSelections{}
	if value, exists := g.Get("selectedModelsByProfileId"); exists {
		currentSelections = selectionsFromAny(value)
	}
	forProfile := GlobalContextModelSelections{}
	for key, value := range currentSelections[profileID] {
		forProfile[key] = value
	}
	forProfile[role] = title

	currentSelections[profileID] = forProfile
	if err := g.Update("selectedModelsByProfileId", currentSelections); err != nil {
		return nil, err
	}
	return forProfile, nil
}

func selectionsFromAny(value any) map[string]GlobalContextModelSelections {
	result := map[string]GlobalContextModelSelections{}
	profiles, _ := value.(map[string]any)
	for profileID, raw := range profiles {
		roles, _ := raw.(map[string]any)
		selections := GlobalContextModelSelections{}
		for role, title := range roles {
			if title == nil {
				selections[role] = nil
				continue
			}
			if text, ok := title.(string); ok {
				selections[role] = &text
			}
		}
		result[profileID] = selections
	}
	return result
}

var sharedConfigBooleans = map[string]struct{}{
	"allowAnonymousTelemetry":       {},
	"disableIndexing":               {},
	"disableSessionTitles":          {},
	"useChromiumForDocsCrawling":    {},
	"readResponseTTS":               {},
	"useCurrentFileAsContext":       {},
	"enableExperimentalTools":       {},
	"codeMode":                      {},
	"onlyUseSystemMessageTools":     {},
	"codebaseToolCallingOnly":       {},
	"enableStaticContextualization": {},
	"showSessionTabs":               {},
	"codeWrap":                      {},
	"displayRawMarkdown":            {},
	"showChatScrollbar":             {},
	"continueAfterToolRejection":    {},
	"useAutocompleteCache":          {},
}

var sharedConfigNumbers = map[string]struct{}{
	"fontSize":      {},
	"modelTimeout":  {},
	"debounceDelay": {},
}

var sharedConfigEnums = map[string][]string{
	"codeBlockToolbarPosition":            {"top", "bottom"},
	"useAutocompleteMultilineCompletions": {"always", "never", "auto"},
}

// parseSharedConfigInline 校验 shared 对象（未知键会像 zod 一样被丢弃）；
// 任一已知键类型不对则整体失败。
func parseSharedConfigInline(shared map[string]any) (SharedConfigSchema, bool) {
	result := SharedConfigSchema{}
	for key, value := range shared {
		if value == nil {
			continue
		}
		if _, ok := sharedConfigBooleans[key]; ok {
			if _, isBool := value.(bool); !isBool {
				return nil, false
			}
			result[key] = value
			continue
		}
		if _, ok := sharedConfigNumbers[key]; ok {
			if !isJSONNumber(value) {
				return nil, false
			}
			result[key] = value
			continue
		}
		if allowed, ok := sharedConfigEnums[key]; ok {
			text, isString := value.(string)
			if !isString || !containsString(allowed, text) {
				return nil, false
			}
			result[key] = value
			continue
		}
		switch key {
		case "promptPath":
			if _, isString := value.(string); !isString {
				return nil, false
			}
			result[key] = value
		case "disableAutocompleteInFiles":
			if _, valid := stringSlice(value); !valid {
				return nil, false
			}
			result[key] = value
		default:
			// 未知键丢弃。
		}
	}
	return result, true
}

// salvageSharedConfigInline 只抢救安全相关字段（布尔与字符串数组），其余丢弃。
func salvageSharedConfigInline(shared map[string]any) SharedConfigSchema {
	salvaged := SharedConfigSchema{}
	for _, key := range []string{"allowAnonymousTelemetry", "disableIndexing", "disableSessionTitles"} {
		if value, exists := shared[key]; exists {
			if boolean, isBool := value.(bool); isBool {
				salvaged[key] = boolean
			}
		}
	}
	if value, exists := shared["disableAutocompleteInFiles"]; exists {
		if list, valid := stringSlice(value); valid {
			salvaged["disableAutocompleteInFiles"] = list
		}
	}
	return salvaged
}

func isJSONNumber(value any) bool {
	switch value.(type) {
	case float64, float32, int, int64, int32:
		return true
	}
	return false
}

func stringSlice(value any) ([]string, bool) {
	switch list := value.(type) {
	case []string:
		return list, true
	case []any:
		result := make([]string, 0, len(list))
		for _, item := range list {
			text, ok := item.(string)
			if !ok {
				return nil, false
			}
			result = append(result, text)
		}
		return result, true
	}
	return nil, false
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

// inlineTntGlobalPath 是 paths.getTntGlobalPath 的内联版本（顺带创建目录）。
// shortcut: 待 batch 02.3 的 paths.go / batch 02.2 的 global_dir.go 落盘后改为调用导出函数。
func inlineTntGlobalPath() string {
	dir := inlineGlobalDir()
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

// inlineGlobalContextFilePath 是 paths.getGlobalContextFilePath 的内联版本。
func inlineGlobalContextFilePath() string {
	indexDir := filepath.Join(inlineTntGlobalPath(), "index")
	_ = os.MkdirAll(indexDir, 0o755)
	return filepath.Join(indexDir, "globalContext.json")
}
