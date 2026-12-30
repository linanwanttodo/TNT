// 统一设置的写入策略：GUI 通道严格白名单，所有通道拒绝原型污染键、
// project/local 拒绝明文 apiKey，project 拒绝 env，defaultMode 始终校验枚举。
//
// 来源：core/settings/writePolicy.ts
package settings

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

// SettingsWriteLayerName 是可写层名。
type SettingsWriteLayerName string

const (
	WriteLayerUser    SettingsWriteLayerName = "user"
	WriteLayerProject SettingsWriteLayerName = "project"
	WriteLayerLocal   SettingsWriteLayerName = "local"
)

// SettingsWriteChannel 是写入通道。
type SettingsWriteChannel string

const (
	ChannelGUI      SettingsWriteChannel = "gui"
	ChannelInternal SettingsWriteChannel = "internal"
)

// SETTINGS_PERMISSION_MODES 是合法权限模式枚举。
var SETTINGS_PERMISSION_MODES = []string{
	"default",
	"plan",
	"auto",
	"bypassPermissions",
	"dontAsk",
}

// IsSettingsPermissionMode 判断值是否为合法权限模式。
func IsSettingsPermissionMode(value any) bool {
	text, ok := value.(string)
	if !ok {
		return false
	}
	for _, mode := range SETTINGS_PERMISSION_MODES {
		if mode == text {
			return true
		}
	}
	return false
}

var dangerousSegments = map[string]struct{}{
	"__proto__":   {},
	"constructor": {},
	"prototype":   {},
}

// AssertSafeSettingsKey 拒绝点路径中的 __proto__/constructor/prototype。
func AssertSafeSettingsKey(key string) ([]string, error) {
	if strings.TrimSpace(key) == "" {
		return nil, fmt.Errorf("settings key must be a non-empty string")
	}
	parts := strings.Split(key, ".")
	for _, part := range parts {
		if len(part) == 0 {
			return nil, fmt.Errorf("invalid settings key: %s", key)
		}
	}
	for _, part := range parts {
		if _, dangerous := dangerousSegments[part]; dangerous {
			return nil, fmt.Errorf("refusing to write dangerous settings key: %s", key)
		}
	}
	return parts, nil
}

// SafeSettingsValueOptions 控制深层扫描时是否拒绝明文 apiKey。
type SafeSettingsValueOptions struct {
	RejectPlaintextAPIKey bool
}

// AssertSafeSettingsValue 深扫即将写入的值：危险 key 与（可选）明文 apiKey。
func AssertSafeSettingsValue(key string, value any, opts *SafeSettingsValueOptions) error {
	reject := opts != nil && opts.RejectPlaintextAPIKey
	seen := map[uintptr]bool{}
	var visit func(node any, path string) error
	visit = func(node any, path string) error {
		if node == nil {
			return nil
		}
		rv := reflect.ValueOf(node)
		switch rv.Kind() {
		case reflect.Map, reflect.Slice:
			pointer := rv.Pointer()
			if pointer != 0 {
				if seen[pointer] {
					return fmt.Errorf("refusing to write circular settings value at %s", path)
				}
				seen[pointer] = true
				defer delete(seen, pointer)
			}
		default:
			return nil
		}
		if list, ok := anySliceOK(node); ok {
			for index, entry := range list {
				if err := visit(entry, fmt.Sprintf("%s[%d]", path, index)); err != nil {
					return err
				}
			}
			return nil
		}
		record, ok := asRecord(node)
		if !ok {
			return nil
		}
		for childKey, childValue := range record {
			if _, dangerous := dangerousSegments[childKey]; dangerous {
				return fmt.Errorf("refusing to write dangerous settings key: %s.%s", path, childKey)
			}
			if reject && childKey == "apiKey" {
				if text, ok := childValue.(string); ok && len(text) > 0 {
					return fmt.Errorf(`plaintext apiKey is not allowed in project/local settings (%s.apiKey); use {"$env": "NAME"} or {"$secret": "name"}`, path)
				}
			}
			if err := visit(childValue, path+"."+childKey); err != nil {
				return err
			}
		}
		return nil
	}
	if reject && (key == "apiKey" || strings.HasSuffix(key, ".apiKey")) {
		if text, ok := value.(string); ok && len(text) > 0 {
			return fmt.Errorf(`plaintext apiKey is not allowed in project/local settings (%s); use {"$env": "NAME"} or {"$secret": "name"}`, key)
		}
	}
	return visit(value, key)
}

// IsGuiWritableSettingsKey 返回 GUI 通道是否允许写该 key。
func IsGuiWritableSettingsKey(key string, layer SettingsWriteLayerName) bool {
	parts, err := AssertSafeSettingsKey(key)
	if err != nil {
		return false
	}
	top := parts[0]
	second := ""
	third := ""
	if len(parts) > 1 {
		second = parts[1]
	}
	if len(parts) > 2 {
		third = parts[2]
	}

	if len(parts) == 1 {
		if top == "ui" {
			return true
		}
		if top == "defaultMode" {
			return layer != WriteLayerProject
		}
		for _, allowed := range []string{"model", "language", "locale", "outputStyle", "reasoningEffort", "userBrief", "codeMode"} {
			if top == allowed {
				return true
			}
		}
		return false
	}

	switch top {
	case "ui", "autocomplete", "modelRoles":
		return true
	case "permissions":
		return second == "defaultMode" && len(parts) == 2 && layer != WriteLayerProject
	case "indexing", "telemetry", "memory":
		return second == "enabled" && len(parts) == 2
	case "team":
		return second == "autoConvoke" && len(parts) == 2
	case "advisor":
		return len(parts) == 2 && (second == "mode" || second == "model")
	case "context":
		return second == "contextWindow" && len(parts) == 2
	case "tools", "commands", "skills":
		return second == "disabled" && len(parts) == 2
	case "subagents":
		return len(parts) == 3 && (third == "enabled" || third == "model")
	default:
		return false
	}
}

var guiStringKeys = map[string]struct{}{
	"model": {}, "language": {}, "locale": {}, "outputStyle": {},
	"reasoningEffort": {}, "defaultMode": {}, "permissions.defaultMode": {},
	"advisor.mode": {}, "advisor.model": {},
}

var guiAdvisorModes = map[string]struct{}{"session": {}, "model": {}, "agent": {}}

func assertContextWindowWriteValue(key string, value any) error {
	if value == nil {
		return nil
	}
	var raw any
	if key == "context.contextWindow" {
		raw = value
	} else if key == "context" {
		if record, ok := asRecord(value); ok {
			raw = record["contextWindow"]
		}
	}
	if raw == nil {
		return nil
	}
	if windowError := ContextWindowValueError(raw); windowError != "" {
		return fmt.Errorf("settings key context.contextWindow %s", windowError)
	}
	return nil
}

// SettingsWriteRequest 是一次写入策略检查的输入。
type SettingsWriteRequest struct {
	Key     string
	Value   any
	Layer   SettingsWriteLayerName
	Channel SettingsWriteChannel
}

func jsonStringifyLoose(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(encoded)
}

// AssertSettingsWriteAllowed 执行一次写入的策略检查；拒绝时返回带用户可见文案的错误。
func AssertSettingsWriteAllowed(opts SettingsWriteRequest) error {
	key, value, layer, channel := opts.Key, opts.Value, opts.Layer, opts.Channel
	if layer != WriteLayerUser && layer != WriteLayerProject && layer != WriteLayerLocal {
		return fmt.Errorf("invalid settings layer: %s", string(layer))
	}
	if _, err := AssertSafeSettingsKey(key); err != nil {
		return err
	}
	if err := AssertSafeSettingsValue(key, value, &SafeSettingsValueOptions{RejectPlaintextAPIKey: layer != WriteLayerUser}); err != nil {
		return err
	}
	if layer == WriteLayerProject && (key == "env" || strings.HasPrefix(key, "env.")) {
		return fmt.Errorf("env values may be secrets and must not be written to the project settings layer; use the user or local layer")
	}
	var modeValue any
	if key == "defaultMode" || key == "permissions.defaultMode" {
		modeValue = value
	} else if key == "permissions" {
		if record, ok := asRecord(value); ok {
			modeValue = record["defaultMode"]
		}
	}
	if modeValue != nil && !IsSettingsPermissionMode(modeValue) {
		return fmt.Errorf("settings key %s has an invalid permission mode: %s; expected one of: %s",
			key, jsonStringifyLoose(modeValue), strings.Join(SETTINGS_PERMISSION_MODES, ", "))
	}
	if err := assertContextWindowWriteValue(key, value); err != nil {
		return err
	}
	if channel == ChannelGUI {
		if !IsGuiWritableSettingsKey(key, layer) {
			return fmt.Errorf("settings key is not writable from the GUI channel: %s (layer: %s)", key, string(layer))
		}
		if value != nil {
			if _, inSet := guiStringKeys[key]; inSet {
				if _, ok := value.(string); !ok {
					return fmt.Errorf("settings key %s must be a string", key)
				}
			}
			if key == "defaultMode" || key == "permissions.defaultMode" {
				if text, ok := value.(string); ok && strings.ToLower(strings.TrimSpace(text)) == "bypasspermissions" {
					return fmt.Errorf("settings key %s cannot be set to bypassPermissions from the GUI channel; edit the settings file by hand or use a host/CLI flow to opt in explicitly", key)
				}
			}
			if key == "userBrief" || key == "codeMode" {
				if _, ok := value.(bool); !ok {
					return fmt.Errorf("settings key %s must be a boolean", key)
				}
			}
			if strings.HasSuffix(key, ".enabled") || key == "team.autoConvoke" {
				if _, ok := value.(bool); !ok {
					return fmt.Errorf("settings key %s must be a boolean", key)
				}
			}
			if strings.HasSuffix(key, ".disabled") {
				if !isStringArray(value) {
					return fmt.Errorf("settings key %s must be an array of strings", key)
				}
			}
			if key == "advisor.mode" {
				if text, ok := value.(string); ok {
					if _, valid := guiAdvisorModes[text]; !valid {
						return fmt.Errorf("settings key %s has an invalid advisor mode: %s; expected one of: session, model, agent", key, jsonStringifyLoose(value))
					}
				}
			}
		}
	}
	return nil
}
