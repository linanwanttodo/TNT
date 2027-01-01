// 共享 /config 执行器：CLI 文本命令与 TUI 配置面板都走这里。
// 叶子模块，宿主注入设置读取/写入端口。
//
// 来源：core/settings/configCommand.ts
package settings

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// CommonSettingField 是 /config 可浏览/编辑的常用字段。
type CommonSettingField struct {
	Key          string
	Label        string
	LabelZh      string
	Type         string // "enum" | "boolean" | "number" | "string"
	Options      []string
	DefaultValue any
	HasDefault   bool
	Min          *float64
	Max          *float64
}

func numberPointer(v float64) *float64 { return &v }

// COMMON_SETTING_FIELDS 是常用设置字段表。
var COMMON_SETTING_FIELDS = []CommonSettingField{
	{
		Key: "permissions.defaultMode", Label: "Default permission mode", LabelZh: "默认权限模式",
		Type: "enum", Options: []string{"default", "plan", "auto", "dontAsk", "bypassPermissions"},
		DefaultValue: "auto", HasDefault: true,
	},
	{
		Key: "language", Label: "Language", LabelZh: "语言",
		Type: "enum", Options: []string{"zh-CN", "en"},
	},
	{
		Key: "ui.theme", Label: "Theme", LabelZh: "主题",
		Type: "enum", Options: []string{"auto", "dark", "light", "dark-colorblind", "light-colorblind", "dark-ansi", "light-ansi"},
		DefaultValue: "auto", HasDefault: true,
	},
	{
		Key: "reasoningEffort", Label: "Reasoning effort", LabelZh: "推理强度",
		Type: "enum", Options: []string{"off", "low", "medium", "high", "xhigh", "max"},
	},
	{
		Key: "model", Label: "Default model", LabelZh: "默认模型", Type: "string",
	},
	{
		Key: "context.contextWindow", Label: "Context window (tokens)", LabelZh: "上下文窗口（tokens）",
		Type: "number", Min: numberPointer(MIN_CONTEXT_WINDOW_TOKENS), Max: numberPointer(MAX_CONTEXT_WINDOW_TOKENS),
	},
	{
		Key: "ui.fontSize", Label: "Font size", LabelZh: "字号",
		Type: "number", DefaultValue: 14, HasDefault: true,
	},
	{
		Key: "ui.codeWrap", Label: "Wrap code", LabelZh: "代码换行",
		Type: "boolean", DefaultValue: true, HasDefault: true,
	},
	{
		Key: "ui.submitWithCtrlEnter", Label: "Submit with Ctrl+Enter", LabelZh: "Ctrl+Enter 发送",
		Type: "boolean", DefaultValue: true, HasDefault: true,
	},
	{
		Key: "ui.usageSummary", Label: "Usage summary", LabelZh: "用量摘要",
		Type: "enum", Options: []string{"auto", "always", "never"}, DefaultValue: "auto", HasDefault: true,
	},
	{
		Key: "autocomplete.enabled", Label: "Autocomplete", LabelZh: "自动补全",
		Type: "boolean", DefaultValue: true, HasDefault: true,
	},
	{
		Key: "autocomplete.timeout", Label: "Autocomplete timeout (ms)", LabelZh: "自动补全超时（毫秒）",
		Type: "number",
	},
	{
		Key: "telemetry.enabled", Label: "Telemetry", LabelZh: "遥测",
		Type: "boolean", DefaultValue: true, HasDefault: true,
	},
}

// ConfigCommandSource 是来源层的作用域。
type ConfigCommandSource struct {
	Scope string
}

// ConfigCommandLoadResult 是 ports.load 的返回值。
type ConfigCommandLoadResult struct {
	Settings map[string]any
	Sources  map[string]ConfigCommandSource
}

// ConfigCommandPorts 是宿主注入的读写端口。
type ConfigCommandPorts struct {
	Load  func() ConfigCommandLoadResult
	Write func(key string, value any, layer SettingsWriteLayerName) error
}

// ConfigCommandResult 是 /config 执行结果。
type ConfigCommandResult struct {
	Output    string
	OpenPanel bool
}

// SettingsValueAt 按 dot path 从设置里取值。
func SettingsValueAt(settings map[string]any, key string) any {
	var cursor any = settings
	for _, part := range strings.Split(key, ".") {
		record, ok := asRecord(cursor)
		if !ok {
			return nil
		}
		cursor = record[part]
	}
	return cursor
}

// FormatSettingValue 格式化单个设置值用于展示。
func FormatSettingValue(value any) string {
	if value == nil {
		return "(unset)"
	}
	if text, ok := value.(string); ok {
		return text
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(encoded)
}

var secretKeyPattern = regexp.MustCompile(`(?i)^(apiKey|api_key|secret|token|password|passwd|authorization)$`)

// RedactSettingValueForDisplay 遮蔽展示设置值：密钥名与任何 env 段下的字符串都打码。
func RedactSettingValueForDisplay(key string, value any) any {
	var visit func(node any, nodeKey string, inEnv bool) any
	visit = func(node any, nodeKey string, inEnv bool) any {
		if text, ok := node.(string); ok {
			if len(text) > 0 && (inEnv || secretKeyPattern.MatchString(nodeKey)) {
				return "********"
			}
			return text
		}
		if list, ok := anySliceOK(node); ok {
			out := make([]any, len(list))
			for i, entry := range list {
				out[i] = visit(entry, nodeKey, inEnv)
			}
			return out
		}
		if record, ok := asRecord(node); ok {
			out := map[string]any{}
			for childKey, childValue := range record {
				out[childKey] = visit(childValue, childKey, inEnv || childKey == "env")
			}
			return out
		}
		return node
	}
	segments := strings.Split(key, ".")
	lastSegment := key
	if len(segments) > 0 {
		lastSegment = segments[len(segments)-1]
	}
	inEnv := false
	for _, segment := range segments {
		if segment == "env" {
			inEnv = true
			break
		}
	}
	return visit(value, lastSegment, inEnv)
}

// CycleSettingValue 返回面板里循环切换的下一个值；不可循环时返回 nil。
func CycleSettingValue(field CommonSettingField, current any) any {
	if field.Type == "boolean" {
		value := current
		if value == nil {
			value = field.DefaultValue
		}
		if value == nil {
			value = false
		}
		flag, _ := value.(bool)
		return !flag
	}
	if field.Type == "enum" && len(field.Options) > 0 {
		value := current
		if value == nil {
			value = field.DefaultValue
		}
		text := fmt.Sprint(value)
		index := -1
		for i, option := range field.Options {
			if option == text {
				index = i
				break
			}
		}
		return field.Options[(index+1)%len(field.Options)]
	}
	return nil
}

func parseConfigValue(field CommonSettingField, raw string) (any, error) {
	if field.Type == "boolean" {
		switch strings.ToLower(raw) {
		case "true", "on", "yes", "1":
			return true, nil
		case "false", "off", "no", "0":
			return false, nil
		}
		return nil, fmt.Errorf("%s expects true or false, got %q", field.Key, raw)
	}
	if field.Type == "number" {
		value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return nil, fmt.Errorf("%s expects a number, got %q", field.Key, raw)
		}
		if field.Key == "context.contextWindow" {
			if windowError := ContextWindowValueError(value); windowError != "" {
				return nil, fmt.Errorf("%s %s", field.Key, windowError)
			}
		}
		if field.Min != nil && value < *field.Min {
			return nil, fmt.Errorf("%s must be at least %v, got %v", field.Key, *field.Min, value)
		}
		if field.Max != nil && value > *field.Max {
			return nil, fmt.Errorf("%s must be at most %v, got %v", field.Key, *field.Max, value)
		}
		return value, nil
	}
	if field.Type == "enum" && len(field.Options) > 0 {
		valid := false
		for _, option := range field.Options {
			if option == raw {
				valid = true
				break
			}
		}
		if !valid {
			return nil, fmt.Errorf("%s expects one of %s, got %q", field.Key, strings.Join(field.Options, "|"), raw)
		}
	}
	return raw, nil
}

// ListCommonSettings 列出常用设置当前值、来源与标签。
func ListCommonSettings(ports ConfigCommandPorts, zh bool) string {
	loaded := ports.Load()
	lines := make([]string, 0, len(COMMON_SETTING_FIELDS))
	for _, field := range COMMON_SETTING_FIELDS {
		value := SettingsValueAt(loaded.Settings, field.Key)
		if value == nil && field.HasDefault {
			value = field.DefaultValue
		}
		source := "default"
		if sourceInfo, ok := loaded.Sources[field.Key]; ok && sourceInfo.Scope != "" {
			source = sourceInfo.Scope
		}
		label := field.Label
		if zh {
			label = field.LabelZh
		}
		lines = append(lines, fmt.Sprintf("%s = %s  [%s]  %s", field.Key, FormatSettingValue(value), source, label))
	}
	return strings.Join(lines, "\n")
}

type parsedConfigArgs struct {
	positionals []string
	layer       SettingsWriteLayerName
	err         string
}

func parseLayerFlags(rest []string) parsedConfigArgs {
	layer := WriteLayerUser
	positionals := []string{}
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		switch arg {
		case "--layer":
			i++
			candidate := ""
			if i < len(rest) {
				candidate = rest[i]
			}
			if candidate != "user" && candidate != "project" && candidate != "local" {
				return parsedConfigArgs{positionals: positionals, layer: layer, err: fmt.Sprintf("--layer expects user|project|local, got %q", candidate)}
			}
			layer = SettingsWriteLayerName(candidate)
		case "--project":
			layer = WriteLayerProject
		case "--user":
			layer = WriteLayerUser
		case "--local":
			layer = WriteLayerLocal
		default:
			positionals = append(positionals, arg)
		}
	}
	return parsedConfigArgs{positionals: positionals, layer: layer}
}

func findCommonField(key string) *CommonSettingField {
	for i := range COMMON_SETTING_FIELDS {
		if COMMON_SETTING_FIELDS[i].Key == key {
			return &COMMON_SETTING_FIELDS[i]
		}
	}
	return nil
}

func knownSettingKeys() string {
	keys := make([]string, 0, len(COMMON_SETTING_FIELDS))
	for _, field := range COMMON_SETTING_FIELDS {
		keys = append(keys, field.Key)
	}
	return strings.Join(keys, ", ")
}

// ExecuteConfigCommand 执行 /config 文本命令。
func ExecuteConfigCommand(args []string, ports ConfigCommandPorts, zh bool) ConfigCommandResult {
	if len(args) == 0 {
		return ConfigCommandResult{OpenPanel: true}
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "list":
		return ConfigCommandResult{Output: ListCommonSettings(ports, zh)}
	case "get":
		if len(rest) == 0 || rest[0] == "" {
			return ConfigCommandResult{Output: "Usage: /config get <key>"}
		}
		key := rest[0]
		loaded := ports.Load()
		field := findCommonField(key)
		value := SettingsValueAt(loaded.Settings, key)
		if value == nil && field != nil && field.HasDefault {
			value = field.DefaultValue
		}
		source := "default"
		if sourceInfo, ok := loaded.Sources[key]; ok && sourceInfo.Scope != "" {
			source = sourceInfo.Scope
		}
		return ConfigCommandResult{Output: fmt.Sprintf("%s = %s  [%s]", key, FormatSettingValue(RedactSettingValueForDisplay(key, value)), source)}
	case "set":
		parsed := parseLayerFlags(rest)
		if parsed.err != "" {
			return ConfigCommandResult{Output: parsed.err}
		}
		key := ""
		valueParts := []string{}
		if len(parsed.positionals) > 0 {
			key = parsed.positionals[0]
			valueParts = parsed.positionals[1:]
		}
		field := findCommonField(key)
		if field == nil {
			return ConfigCommandResult{Output: fmt.Sprintf("Unknown setting %q. Known: %s", key, knownSettingKeys())}
		}
		raw := strings.TrimSpace(strings.Join(valueParts, " "))
		if raw == "" {
			return ConfigCommandResult{Output: fmt.Sprintf("Usage: /config set %s <value> [--layer user|project|local]", key)}
		}
		value, err := parseConfigValue(*field, raw)
		if err != nil {
			return ConfigCommandResult{Output: err.Error()}
		}
		if writeErr := ports.Write(key, value, parsed.layer); writeErr != nil {
			return ConfigCommandResult{Output: writeErr.Error()}
		}
		return ConfigCommandResult{Output: fmt.Sprintf("%s = %s  [%s]", key, FormatSettingValue(value), parsed.layer)}
	case "unset":
		parsed := parseLayerFlags(rest)
		if parsed.err != "" {
			return ConfigCommandResult{Output: parsed.err}
		}
		key := ""
		if len(parsed.positionals) > 0 {
			key = parsed.positionals[0]
		}
		if key == "" {
			return ConfigCommandResult{Output: "Usage: /config unset <key>"}
		}
		field := findCommonField(key)
		if field == nil {
			return ConfigCommandResult{Output: fmt.Sprintf("Unknown setting %q. Known: %s", key, knownSettingKeys())}
		}
		loaded := ports.Load()
		current := SettingsValueAt(loaded.Settings, key)
		if writeErr := ports.Write(key, nil, parsed.layer); writeErr != nil {
			return ConfigCommandResult{Output: writeErr.Error()}
		}
		if current == nil {
			return ConfigCommandResult{Output: fmt.Sprintf("%s was not set in the %s layer.", key, parsed.layer)}
		}
		return ConfigCommandResult{Output: fmt.Sprintf("Removed %s from the %s layer.", key, parsed.layer)}
	}
	return ConfigCommandResult{Output: "Usage: /config [list | get <key> | set <key> <value> | unset <key> [--layer user|project|local]]"}
}
