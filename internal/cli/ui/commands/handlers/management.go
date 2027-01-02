// 管理类命令（/context、/permissions、/config）：读真实文件与服务，
// 走 CLI 其它地方同一套写入机制；这里不渲染不会改变行为的控件。
//
// 来源：extensions/cli/src/ui/commands/handlers/management.ts
package handlers

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	cliPermissions "github.com/linanwanttodo/TNT/internal/cli/permissions"
	"github.com/linanwanttodo/TNT/internal/cli/services"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ---------------------------------------------------------------------------
// /context
// ---------------------------------------------------------------------------

// HandleContext 处理 /context（无参数报告占用，有参数设置窗口）。
func HandleContext(args []string, depsArgs ...ManagementDeps) SlashCommandResult {
	deps := firstDeps(depsArgs)
	if len(args) > 0 {
		value, problem := ParseContextWindowArgument(args)
		if problem != "" {
			return SlashCommandResult{Output: problem, LocalOnly: true}
		}
		file := settings.GetUserSettingsPath(deps.HomeDir)
		if err := coreconfig.WriteSettingValue("context.contextWindow", *value, "user", CwdOf(deps)); err != nil {
			return SlashCommandResult{
				Output:    i18n.T("context.setFailed", map[string]any{"message": err.Error()}),
				LocalOnly: true,
			}
		}
		return SlashCommandResult{
			Output: i18n.T("context.setDone", map[string]any{
				"value": int(*value),
				"exact": FormatContextTokens(*value),
				"file":  file,
			}),
			LocalOnly: true,
		}
	}

	return ReportContextUsage(session.GetCurrentSession(), ResolveContextLimit(), deps)
}

// ---------------------------------------------------------------------------
// /permissions
// ---------------------------------------------------------------------------

var permissionLists = []string{"allow", "ask", "deny"}

func isPermissionList(value string) bool {
	for _, list := range permissionLists {
		if list == value {
			return true
		}
	}
	return false
}

func listPermissions(deps ManagementDeps) SlashCommandResult {
	cwd := CwdOf(deps)
	mode := ""
	if services.Services.ToolPermissions != nil {
		mode = string(services.Services.ToolPermissions.GetCurrentMode())
	}
	lines := []string{i18n.T("permissions.mode", map[string]any{"mode": mode})}
	anyRule := false
	for _, file := range settings.GetEffectiveSettingsFilePaths(cwd, deps.HomeDir) {
		loaded := settings.ReadSettingsFile(file)
		if loaded == nil {
			continue
		}
		rawPermissions, ok := loaded["permissions"].(map[string]any)
		if !ok {
			continue
		}
		for _, list := range permissionLists {
			rules, ok := rawPermissions[list].([]any)
			if !ok {
				continue
			}
			for _, rawRule := range rules {
				rule, ok := rawRule.(string)
				if !ok {
					continue
				}
				anyRule = true
				lines = append(lines, i18n.T("permissions.rule", map[string]any{
					"list":  list,
					"rule":  rule,
					"layer": LayerLabel(file, cwd),
					"file":  file,
				}))
			}
		}
	}
	if !anyRule {
		lines = append(lines, i18n.T("permissions.none", nil))
	}
	if len(coreconfig.ProjectConfigFiles(cwd)) > 0 && !coreconfig.IsProjectTrusted(cwd) {
		lines = append(lines, i18n.T("permissions.untrusted", nil))
	}
	lines = append(lines,
		i18n.T("permissions.usageList", nil),
		i18n.T("permissions.modeUsage", map[string]any{"modes": strings.Join(permissionModeStrings(), "|")}),
	)
	return SlashCommandResult{Output: strings.Join(lines, "\n"), LocalOnly: true}
}

func permissionModeStrings() []string {
	out := make([]string, 0, len(permissions.PermissionModes))
	for _, mode := range permissions.PermissionModes {
		out = append(out, string(mode))
	}
	return out
}

func editPermissionRule(action, list, rule string, deps ManagementDeps) SlashCommandResult {
	if !isPermissionList(list) || rule == "" {
		return SlashCommandResult{
			Output:    i18n.T("permissions.editUsage", map[string]any{"action": action}),
			LocalOnly: true,
		}
	}
	permissionList := list
	// 加载器解析不了的规则绝不能写进共享文件。
	policy := permissions.PermissionPolicy(permissionList)
	if permissionList == "deny" {
		policy = permissions.PermissionExclude
	}
	if _, err := cliPermissions.ParseToolPattern(rule, policy); err != nil {
		return SlashCommandResult{
			Output: i18n.T("permissions.invalidRule", map[string]any{
				"rule":    rule,
				"message": err.Error(),
			}),
			LocalOnly: true,
		}
	}
	file := settings.GetUserSettingsPath(deps.HomeDir)
	changed := false
	refused := ""
	_, _ = cliPermissions.WithPermissionWriteLock(file+".lock", func() (struct{}, error) {
		_, statErr := os.Stat(file)
		existed := statErr == nil
		parsed := settings.ReadSettingsFile(file)
		// 文件存在却解析不了不等于空文件：写 {} 会抹掉用户的其他设置。
		if existed && parsed == nil {
			refused = i18n.T("settings.malformedFileRefuse", map[string]any{"path": file})
			return struct{}{}, nil
		}
		current := parsed
		if current == nil {
			current = map[string]any{}
		}
		rawPermissions := current["permissions"]
		if rawPermissions != nil {
			if _, ok := rawPermissions.(map[string]any); !ok {
				refused = i18n.T("settings.permissionsNotObject", map[string]any{"path": file})
				return struct{}{}, nil
			}
		}
		permissionsMap := map[string]any{}
		if existing, ok := rawPermissions.(map[string]any); ok {
			for key, value := range existing {
				permissionsMap[key] = value
			}
		}
		if existingList, ok := permissionsMap[permissionList]; ok {
			if _, isArray := existingList.([]any); !isArray {
				refused = i18n.T("settings.permissionsAllowNotArray", map[string]any{"path": file})
				return struct{}{}, nil
			}
		}
		currentRules := []string{}
		if existing, ok := permissionsMap[permissionList].([]any); ok {
			for _, entry := range existing {
				if text, ok := entry.(string); ok {
					currentRules = append(currentRules, text)
				}
			}
		}
		next := currentRules
		if action == "add" {
			found := false
			for _, entry := range currentRules {
				if entry == rule {
					found = true
					break
				}
			}
			if !found {
				next = append(append([]string{}, currentRules...), rule)
			}
		} else {
			filtered := []string{}
			for _, entry := range currentRules {
				if entry != rule {
					filtered = append(filtered, entry)
				}
			}
			next = filtered
		}
		changed = len(next) != len(currentRules)
		if !changed {
			return struct{}{}, nil
		}
		nextAny := make([]any, len(next))
		for i, entry := range next {
			nextAny[i] = entry
		}
		permissionsMap[permissionList] = nextAny
		merged := map[string]any{}
		for key, value := range current {
			merged[key] = value
		}
		merged["permissions"] = permissionsMap
		_ = os.MkdirAll(filepath.Dir(file), 0o755)
		encoded, err := json.MarshalIndent(merged, "", "  ")
		if err == nil {
			_ = util.WriteFileAtomically(file, string(encoded)+"\n")
		}
		return struct{}{}, nil
	}, nil)
	if refused != "" {
		return SlashCommandResult{Output: refused, LocalOnly: true}
	}
	if !changed {
		key := "permissions.notFound"
		if action == "add" {
			key = "permissions.alreadyPresent"
		}
		return SlashCommandResult{
			Output:    i18n.T(key, map[string]any{"list": permissionList, "rule": rule}),
			LocalOnly: true,
		}
	}
	key := "permissions.removed"
	if action == "add" {
		key = "permissions.added"
	}
	return SlashCommandResult{
		Output: i18n.T(key, map[string]any{
			"list": permissionList,
			"rule": rule,
			"file": file,
		}),
		LocalOnly: true,
	}
}

// HandlePermissions 处理 /permissions 的 list/add/remove/mode。
func HandlePermissions(args []string, depsArgs ...ManagementDeps) SlashCommandResult {
	deps := firstDeps(depsArgs)
	sub := "list"
	if len(args) > 0 && args[0] != "" {
		sub = strings.ToLower(strings.TrimSpace(args[0]))
	}
	if sub == "list" {
		return listPermissions(deps)
	}
	if sub == "add" || sub == "remove" {
		list := ""
		if len(args) > 1 {
			list = args[1]
		}
		rule := ""
		if len(args) > 2 {
			rule = strings.TrimSpace(strings.Join(args[2:], " "))
		}
		return editPermissionRule(sub, list, rule, deps)
	}
	if sub == "mode" {
		requested := ""
		if len(args) > 1 {
			requested = strings.TrimSpace(args[1])
		}
		modesList := permissionModeStrings()
		modes := strings.Join(modesList, ", ")
		isKnownMode := false
		for _, mode := range modesList {
			if mode == requested {
				isKnownMode = true
				break
			}
		}
		currentMode := ""
		if services.Services.ToolPermissions != nil {
			currentMode = string(services.Services.ToolPermissions.GetCurrentMode())
		}
		if requested == "" {
			return SlashCommandResult{
				Output:    i18n.T("permissions.modeStatus", map[string]any{"mode": currentMode, "modes": modes}),
				LocalOnly: true,
			}
		}
		if !isKnownMode {
			return SlashCommandResult{
				Output:    i18n.T("permissions.modeUnknown", map[string]any{"mode": requested, "modes": modes}),
				LocalOnly: true,
			}
		}
		normalized := permissions.NormalizePermissionMode(requested)
		if services.Services.ToolPermissions != nil && normalized != nil {
			services.Services.ToolPermissions.SwitchMode(*normalized)
		}
		return SlashCommandResult{
			Output:    i18n.T("permissions.modeSwitched", map[string]any{"mode": requested}),
			LocalOnly: true,
		}
	}
	return SlashCommandResult{Output: i18n.T("permissions.usage", nil), LocalOnly: true}
}

// ---------------------------------------------------------------------------
// /config
// ---------------------------------------------------------------------------

// ConfigKeySpec 描述 settings 已知键的类型与提示。
type ConfigKeySpec struct {
	Type   string
	Values []string
	Hint   string
}

// KnownConfigKeys 是 TNT 实际会读取的 settings 键；其余键一律拒绝并列出此表，
// 而不是写进没人读的文件。对象型配置（permissions、hooks、env）各有自己的命令。
var KnownConfigKeys = map[string]ConfigKeySpec{
	"locale": {
		Type:   "enum",
		Values: []string{"en", "zh-CN"},
		Hint:   "config.hint.locale",
	},
	"outputStyle": {
		Type: "string",
		Hint: "config.hint.outputStyle",
	},
	"defaultMode": {
		Type:   "enum",
		Values: permissionModeStrings(),
		Hint:   "config.hint.defaultMode",
	},
	"reasoningEffort": {
		Type:   "enum",
		Values: []string{"off", "low", "medium", "high", "xhigh", "max", "default"},
		Hint:   "config.hint.reasoningEffort",
	},
	"userBrief":        {Type: "boolean", Hint: "config.hint.userBrief"},
	"fullMode":         {Type: "boolean", Hint: "config.hint.fullMode"},
	"team.autoConvoke": {Type: "boolean", Hint: "config.hint.teamAutoConvoke"},
	"disableAllHooks":  {Type: "boolean", Hint: "config.hint.disableAllHooks"},
	"enabledPlugins":   {Type: "string[]", Hint: "config.hint.enabledPlugins"},
	"disabledHooks":    {Type: "string[]", Hint: "config.hint.disabledHooks"},
	"notify":           {Type: "string[]", Hint: "config.hint.notify"},
}

// knownConfigKeyOrder 保持 TS 对象的声明顺序，输出可读且稳定。
var knownConfigKeyOrder = []string{
	"locale", "outputStyle", "defaultMode", "reasoningEffort", "userBrief", "fullMode",
	"team.autoConvoke", "disableAllHooks", "enabledPlugins", "disabledHooks", "notify",
}

func effectiveConfigValue(key string, deps ManagementDeps) (any, string) {
	var value any
	source := ""
	for _, file := range settings.GetEffectiveSettingsFilePaths(CwdOf(deps), deps.HomeDir) {
		loaded := settings.ReadSettingsFile(file)
		if loaded == nil {
			continue
		}
		if found, ok := loaded[key]; ok {
			value = found
			source = file
		}
	}
	return value, source
}

func parseConfigValue(key string, spec ConfigKeySpec, raw string) (any, string) {
	switch spec.Type {
	case "boolean":
		if raw == "true" {
			return true, ""
		}
		if raw == "false" {
			return false, ""
		}
		return nil, i18n.T("config.booleanExpected", map[string]any{"key": key, "raw": raw})
	case "enum":
		for _, allowed := range spec.Values {
			if allowed == raw {
				return raw, ""
			}
		}
		return nil, i18n.T("config.enumExpected", map[string]any{
			"key":    key,
			"values": strings.Join(spec.Values, ", "),
			"raw":    raw,
		})
	case "string[]":
		entries := []string{}
		for _, entry := range strings.Split(raw, ",") {
			trimmed := strings.TrimSpace(entry)
			if trimmed != "" {
				entries = append(entries, trimmed)
			}
		}
		return entries, ""
	default:
		if raw != "" {
			return raw, ""
		}
		return nil, i18n.T("config.stringExpected", map[string]any{"key": key})
	}
}

func configLayerFile(layer string, deps ManagementDeps) string {
	if layer == "user" {
		return settings.GetUserSettingsPath(deps.HomeDir)
	}
	if layer == "project" {
		return settings.GetProjectSettingsPath(CwdOf(deps))
	}
	return ""
}

func jsonText(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(encoded)
}

// HandleConfig 处理管理用 /config（与 config.go 的 TUI 版 /config 区分：
// 本函数是 management.ts 的 KNOWN_CONFIG_KEYS 版，由 /config 的旧路径保留）。
func HandleManagementConfig(args []string, deps ManagementDeps) SlashCommandResult {
	sub := "list"
	if len(args) > 0 && args[0] != "" {
		sub = strings.ToLower(strings.TrimSpace(args[0]))
	}

	if sub == "list" {
		lines := make([]string, 0, len(knownConfigKeyOrder))
		for _, key := range knownConfigKeyOrder {
			spec := KnownConfigKeys[key]
			value, source := effectiveConfigValue(key, deps)
			shown := i18n.T("config.unsetValue", nil)
			if value != nil {
				shown = jsonText(value)
			}
			sourceText := ""
			if source != "" {
				sourceText = i18n.T("config.source", map[string]any{"source": source})
			}
			lines = append(lines, i18n.T("config.line", map[string]any{
				"key":    key,
				"value":  shown,
				"source": sourceText,
				"hint":   i18n.T(spec.Hint, nil),
			}))
		}
		out := []string{i18n.T("config.knownKeys", nil)}
		out = append(out, lines...)
		out = append(out,
			i18n.T("config.hint.getSet", nil),
			i18n.T("config.hint.otherCommands", nil),
		)
		return SlashCommandResult{Output: strings.Join(out, "\n"), LocalOnly: true}
	}

	layer := "user"
	for _, arg := range args {
		if arg == "--project" {
			layer = "project"
		}
	}
	rest := []string{}
	if len(args) > 1 {
		for _, arg := range args[1:] {
			if arg != "--project" && arg != "--user" {
				rest = append(rest, arg)
			}
		}
	}
	key := ""
	if len(rest) > 0 {
		key = rest[0]
	}
	spec, known := KnownConfigKeys[key]
	if !known {
		return SlashCommandResult{
			Output: i18n.T("config.unknownKey", map[string]any{
				"key":  key,
				"keys": strings.Join(knownConfigKeyOrder, ", "),
			}),
			LocalOnly: true,
		}
	}

	if sub == "get" {
		value, source := effectiveConfigValue(key, deps)
		if value == nil {
			return SlashCommandResult{
				Output:    i18n.T("config.unsetEverywhere", map[string]any{"key": key, "hint": i18n.T(spec.Hint, nil)}),
				LocalOnly: true,
			}
		}
		return SlashCommandResult{
			Output: i18n.T("config.valueOf", map[string]any{
				"key":    key,
				"value":  jsonText(value),
				"source": source,
			}),
			LocalOnly: true,
		}
	}

	file := configLayerFile(layer, deps)
	if sub == "set" {
		raw := ""
		if len(rest) > 1 {
			raw = strings.TrimSpace(strings.Join(rest[1:], " "))
		}
		parsed, problem := parseConfigValue(key, spec, raw)
		if problem != "" {
			return SlashCommandResult{Output: problem, LocalOnly: true}
		}
		if err := settings.WriteSettingsValue(file, key, parsed); err != nil {
			return SlashCommandResult{Output: err.Error(), LocalOnly: true}
		}
		if key == "locale" {
			// 唯一能立即生效的键；其余键在启动或下个会话读取，输出里如实说明。
			if text, ok := parsed.(string); ok {
				for _, locale := range i18n.Locales {
					if strings.EqualFold(string(locale), text) {
						i18n.SetLocale(locale)
						break
					}
				}
			}
		}
		trustNote := ""
		if layer == "project" && !coreconfig.IsProjectTrusted(CwdOf(deps)) {
			trustNote = i18n.T("config.trustedNote", nil)
		}
		return SlashCommandResult{
			Output: i18n.T("config.setDone", map[string]any{
				"key":       key,
				"value":     jsonText(parsed),
				"file":      file,
				"layer":     layer,
				"trustNote": trustNote,
			}),
			LocalOnly: true,
		}
	}
	if sub == "unset" {
		removed := settings.DeleteSettingsValue(file, key)
		keyName := "config.notSet"
		if removed {
			keyName = "config.removed"
		}
		return SlashCommandResult{
			Output: i18n.T(keyName, map[string]any{
				"key":   key,
				"file":  file,
				"layer": layer,
			}),
			LocalOnly: true,
		}
	}
	return SlashCommandResult{Output: i18n.T("config.usage", nil), LocalOnly: true}
}
