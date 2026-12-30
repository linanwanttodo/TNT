// 键绑定的人类可读格式化（如 "Ctrl+C"）。
//
// 来源：extensions/cli/src/ui/key/keybindingUtils.ts（移植自 gemini-cli，Apache-2.0）
package key

import (
	"os"
	"strings"
)

var keyNameMap = map[string]string{
	"enter":     "Enter",
	"escape":    "Esc",
	"backspace": "Backspace",
	"delete":    "Delete",
	"up":        "Up",
	"down":      "Down",
	"left":      "Left",
	"right":     "Right",
	"pageup":    "Page Up",
	"pagedown":  "Page Down",
	"home":      "Home",
	"end":       "End",
	"tab":       "Tab",
	"space":     "Space",
}

type modifierMap struct {
	ctrl  string
	alt   string
	shift string
	cmd   string
}

var modifierMaps = map[string]modifierMap{
	"darwin":  {ctrl: "Ctrl", alt: "Option", shift: "Shift", cmd: "Cmd"},
	"win32":   {ctrl: "Ctrl", alt: "Alt", shift: "Shift", cmd: "Win"},
	"linux":   {ctrl: "Ctrl", alt: "Alt", shift: "Shift", cmd: "Super"},
	"default": {ctrl: "Ctrl", alt: "Alt", shift: "Shift", cmd: "Cmd/Win"},
}

// FormatKeyBinding 把单个 KeyBinding 格式化成可读字符串。
func FormatKeyBinding(binding KeyBinding, platform string) string {
	activePlatform := platform
	if activePlatform == "" {
		if os.Getenv("FORCE_GENERIC_KEYBINDING_HINTS") != "" {
			activePlatform = "default"
		} else {
			activePlatform = platformKey()
		}
	}
	modMap, ok := modifierMaps[activePlatform]
	if !ok {
		modMap = modifierMaps["default"]
	}
	parts := make([]string, 0, 5)
	if binding.Ctrl {
		parts = append(parts, modMap.ctrl)
	}
	if binding.Alt {
		parts = append(parts, modMap.alt)
	}
	if binding.Shift {
		parts = append(parts, modMap.shift)
	}
	if binding.Cmd {
		parts = append(parts, modMap.cmd)
	}
	keyName, ok := keyNameMap[binding.Name]
	if !ok {
		keyName = strings.ToUpper(binding.Name)
	}
	parts = append(parts, keyName)
	return strings.Join(parts, "+")
}

// FormatCommand 格式化某命令的主键绑定（第一个绑定）。
func FormatCommand(command Command, config KeyBindingConfig, platform string) string {
	bindings, ok := config[command]
	if !ok || len(bindings) == 0 {
		return ""
	}
	return FormatKeyBinding(bindings[0], platform)
}
