// 把按键对象翻译成 ANSI 转义序列（用于向伪终端发送控制字符）。
//
// 来源：extensions/cli/src/ui/key/keyToAnsi.ts（移植自 gemini-cli，Apache-2.0）
package key

// 注意：TS 从 contexts/KeypressContext 导入 Key；Go 侧 Key 定义在同包 key，见 key_bindings.go。

var specialKeys = map[string]string{
	"up":        "\x1b[A",
	"down":      "\x1b[B",
	"right":     "\x1b[C",
	"left":      "\x1b[D",
	"escape":    "\x1b",
	"tab":       "\t",
	"backspace": "\x7f",
	"delete":    "\x1b[3~",
	"home":      "\x1b[H",
	"end":       "\x1b[F",
	"pageup":    "\x1b[5~",
	"pagedown":  "\x1b[6~",
	"enter":     "\r",
}

// KeyToAnsi 把按键对象翻译成对应的 ANSI 转义序列；无映射时 ok 为 false。
func KeyToAnsi(key Key) (string, bool) {
	if key.Ctrl && len(key.Name) == 1 && key.Name[0] >= 'a' && key.Name[0] <= 'z' {
		// Ctrl + letter (A-Z maps to 1-26, e.g., Ctrl+C is \x03)
		return string(rune(key.Name[0] - 'a' + 1)), true
	}
	if sequence, ok := specialKeys[key.Name]; ok {
		return sequence, true
	}
	// If it's a simple character, return it.
	if !key.Ctrl && !key.Cmd && key.Sequence != "" {
		return key.Sequence, true
	}
	return "", false
}
