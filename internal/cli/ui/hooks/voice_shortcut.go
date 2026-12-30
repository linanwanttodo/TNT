// 判断一次按键是否应切换语音输入。旧终端把 Ctrl+Space 发成裸 NUL，
// 用户绑定 ctrl+space 时在这些终端仍能生效，而默认配置不会到处占用 Ctrl+Space。
//
// 来源：extensions/cli/src/ui/hooks/voiceShortcut.ts
package hooks

import "github.com/linanwanttodo/TNT/internal/cli/ui/key"

func keyToKeyBindingKey(keyValue Key) key.Key {
	return key.Key{
		Name:       keyValue.Name,
		Shift:      keyValue.Shift,
		Alt:        keyValue.Alt,
		Ctrl:       keyValue.Ctrl,
		Cmd:        keyValue.Cmd,
		Insertable: keyValue.Insertable,
		Sequence:   keyValue.Sequence,
	}
}

// IsVoiceToggleKey 报告按键是否触发语音输入切换。
func IsVoiceToggleKey(keyValue Key, matchers key.KeyMatchers) bool {
	matcher := matchers[key.CommandVoiceModePTT]
	if matcher == nil {
		return false
	}
	if matcher(keyToKeyBindingKey(keyValue)) {
		return true
	}
	if keyValue.Sequence == "\u0000" {
		normalized := keyToKeyBindingKey(keyValue)
		normalized.Name = "space"
		normalized.Ctrl = true
		normalized.Shift = false
		normalized.Alt = false
		normalized.Cmd = false
		return matcher(normalized)
	}
	return false
}
