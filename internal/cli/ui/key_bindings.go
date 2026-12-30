// 界面实际响应的键盘快捷键清单（/help 与文档表共用同一份）。
//
// The keyboard shortcuts this interface actually answers to, in one place.
//
// `/help` printed a hand-written list while the key handlers lived in three other
// files, so the two drifted: question mark? Reasoning fold? Background? The list
// here is the one `/help` renders and the one the documentation table is checked
// against, which is what keeps a shortcut from existing nowhere but the key
// handler.
//
// The *dispatch* stays where each key is answered - this file does not bind
// anything. It is the contract between the handlers and what a reader is told.
//
// 来源：extensions/cli/src/ui/keyBindings.ts
package ui

// KeyBindingRow 是帮助表里的一行快捷键说明（TS 的 KeyBinding 接口）。
type KeyBindingRow struct {
	// Keys 是读者输入的样子；`/` 分隔同一动作的替代键。
	Keys string
	// DescriptionKey 是 i18n 文案 key。
	DescriptionKey string
	// When 非空表示只有该功能开启时才生效；条件行不进默认文档表。
	When string
}

// KeyBindings 是 /help 渲染、文档表校验的唯一快捷键清单。
var KeyBindings = []KeyBindingRow{
	{Keys: "Enter", DescriptionKey: "help.navigationSubmit"},
	{Keys: "Shift+Enter", DescriptionKey: "help.navigationNewLine"},
	{Keys: "Tab", DescriptionKey: "help.navigationComplete"},
	{Keys: "Up/Down", DescriptionKey: "help.navigationMove"},
	{Keys: "Shift+Tab", DescriptionKey: "help.controlsModes"},
	{Keys: "Esc", DescriptionKey: "help.controlsCancel"},
	{Keys: "Ctrl+F", DescriptionKey: "help.controlsHistory"},
	{Keys: "Ctrl+P", DescriptionKey: "help.controlsPalette"},
	{Keys: "Ctrl+O", DescriptionKey: "help.controlsReasoning"},
	{Keys: "Ctrl+B", DescriptionKey: "help.controlsBackground"},
	{Keys: "Ctrl+X/Ctrl+R", DescriptionKey: "help.controlsQueueRemove"},
	{Keys: "Ctrl+V", DescriptionKey: "help.controlsPaste"},
	{Keys: "Ctrl+Q", DescriptionKey: "help.controlsVoice"},
	{Keys: "PageUp/PageDown", DescriptionKey: "help.controlsScrollPage"},
	{Keys: "Ctrl+T", DescriptionKey: "help.controlsMouse"},
	{Keys: "Shift+Up/Shift+Down", DescriptionKey: "help.controlsSelectRows"},
	{Keys: "Shift+Left/Shift+Right", DescriptionKey: "help.controlsSelectCells"},
	{Keys: "Shift+Home/Shift+End", DescriptionKey: "help.controlsSelectLine"},
	{Keys: "Ctrl+Shift+A", DescriptionKey: "help.controlsSelectAll"},
	{Keys: "Ctrl+Shift+C", DescriptionKey: "help.controlsCopy"},
	{Keys: "Home/End", DescriptionKey: "help.controlsTranscriptHome"},
	{Keys: "Ctrl+End", DescriptionKey: "help.controlsTranscriptTail"},
	{Keys: "Ctrl+L", DescriptionKey: "help.controlsClearScreen"},
	{Keys: "Ctrl+C", DescriptionKey: "help.controlsClearInput"},
	{Keys: "Ctrl+D", DescriptionKey: "help.controlsExit"},
	{Keys: "Esc", DescriptionKey: "help.vimNormal", When: "vim"},
	{Keys: "i a I A o O", DescriptionKey: "help.vimInsert", When: "vim"},
	{Keys: "h j k l w b e 0 ^ $ gg G", DescriptionKey: "help.vimMotions", When: "vim"},
	{Keys: "d c y x p r ~ J > < u .", DescriptionKey: "help.vimEdits", When: "vim"},
}

// DocumentedKeys 返回文档表应包含的行（不含条件行），按 `/` 拆分。
func DocumentedKeys() []string {
	keys := make([]string, 0, len(KeyBindings)+4)
	for _, binding := range KeyBindings {
		if binding.When != "" {
			continue
		}
		for _, part := range splitOnSlash(binding.Keys) {
			keys = append(keys, part)
		}
	}
	return keys
}

// ActiveKeyBindings 返回当前生效的绑定（供 /help 使用）。
func ActiveKeyBindings(isEnabled func(feature string) bool) []KeyBindingRow {
	rows := make([]KeyBindingRow, 0, len(KeyBindings))
	for _, binding := range KeyBindings {
		if binding.When == "" || (isEnabled != nil && isEnabled(binding.When)) {
			rows = append(rows, binding)
		}
	}
	return rows
}

func splitOnSlash(value string) []string {
	parts := make([]string, 0, 2)
	start := 0
	for i := 0; i < len(value); i++ {
		if value[i] == '/' {
			parts = append(parts, value[start:i])
			start = i + 1
		}
	}
	parts = append(parts, value[start:])
	return parts
}
