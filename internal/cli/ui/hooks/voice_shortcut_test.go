// 语音输入快捷键测试：默认 Ctrl+Q、默认不占 Ctrl+Space、自定义 keybindings.json 覆盖。
//
// 来源：extensions/cli/src/ui/hooks/voiceShortcut.test.ts
package hooks

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/ui/key"
)

func voiceKey(overrides map[string]any) Key {
	k := Key{}
	for field, value := range overrides {
		switch field {
		case "name":
			k.Name = value.(string)
		case "shift":
			k.Shift = value.(bool)
		case "alt":
			k.Alt = value.(bool)
		case "ctrl":
			k.Ctrl = value.(bool)
		case "cmd":
			k.Cmd = value.(bool)
		case "insertable":
			k.Insertable = value.(bool)
		case "sequence":
			k.Sequence = value.(string)
		}
	}
	return k
}

func TestVoiceShortcutDefaults(t *testing.T) {
	if !IsVoiceToggleKey(voiceKey(map[string]any{"name": "q", "ctrl": true, "sequence": "\u0011"}), key.DefaultKeyMatchers) {
		t.Fatal("Ctrl+Q should toggle voice by default")
	}
	// 旧终端把 Ctrl+Space 发成裸 NUL，系统输入法也用它切语言。
	if IsVoiceToggleKey(voiceKey(map[string]any{"name": "space", "ctrl": true, "sequence": "\u0000"}), key.DefaultKeyMatchers) {
		t.Fatal("Ctrl+Space should be left alone by default")
	}
}

func TestVoiceShortcutHonoursUserBinding(t *testing.T) {
	tempDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", tempDir)
	content := `[
  {"command": "app.voiceModePTT", "key": "ctrl+space"},
  {"command": "-app.voiceModePTT", "key": "ctrl+q"}
]`
	if err := os.WriteFile(filepath.Join(tempDir, "keybindings.json"), []byte(content), 0o644); err != nil {
		t.Fatalf("write keybindings: %v", err)
	}
	config, errors, err := key.LoadCustomKeybindings()
	if err != nil {
		t.Fatalf("LoadCustomKeybindings: %v", err)
	}
	if len(errors) != 0 {
		t.Fatalf("errors = %v, want empty", errors)
	}
	matchers := key.CreateKeyMatchers(config)

	// 裸 NUL 与 Kitty 键盘协议下的 modified space 都应匹配。
	if !IsVoiceToggleKey(voiceKey(map[string]any{"name": "`", "ctrl": true, "sequence": "\u0000"}), matchers) {
		t.Fatal("bare NUL should match ctrl+space")
	}
	if !IsVoiceToggleKey(voiceKey(map[string]any{"name": "space", "ctrl": true, "sequence": "\u001b[32;5u"}), matchers) {
		t.Fatal("kitty ctrl+space should match ctrl+space")
	}
	if IsVoiceToggleKey(voiceKey(map[string]any{"name": "q", "ctrl": true, "sequence": "\u0011"}), matchers) {
		t.Fatal("default Ctrl+Q was removed by user binding")
	}
}
