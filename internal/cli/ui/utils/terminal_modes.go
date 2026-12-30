// ANSI 终端模式辅助函数（移植自 gemini-cli 的核心终端工具，TNT 不携带 gemini core）。
// 来源：extensions/cli/src/ui/utils/terminalModes.ts
package utils

import "os"

// stdoutIsTTY 报告 stdout 是否是终端（测试可替换）。
var stdoutIsTTY = func() bool { return isTerminalWriter(os.Stdout) }

// writeStdoutRaw 直接向 stdout 写出（测试可替换）。
var writeStdoutRaw = func(data string) { _, _ = os.Stdout.WriteString(data) }

// isTerminalWriter 报告文件是否是字符设备（对应 Node 的 isTTY）。
func isTerminalWriter(file *os.File) bool {
	if file == nil {
		return false
	}
	info, err := file.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// writeToStdout 仅在 stdout 是终端时写出。
func writeToStdout(data string) {
	if !stdoutIsTTY() {
		return
	}
	writeStdoutRaw(data)
}

// EnableKittyKeyboardProtocol / DisableKittyKeyboardProtocol 开关 kitty 键盘协议。
func EnableKittyKeyboardProtocol()  { writeToStdout("\x1b[>1u") }
func DisableKittyKeyboardProtocol() { writeToStdout("\x1b[<u") }

// EnableModifyOtherKeys / DisableModifyOtherKeys 开关 xterm modifyOtherKeys。
func EnableModifyOtherKeys()  { writeToStdout("\x1b[>4;2m") }
func DisableModifyOtherKeys() { writeToStdout("\x1b[>4;0m") }

// EnableBracketedPasteMode / DisableBracketedPasteMode 开关括号粘贴模式。
func EnableBracketedPasteMode()  { writeToStdout("\x1b[?2004h") }
func DisableBracketedPasteMode() { writeToStdout("\x1b[?2004l") }

// EnableLineWrapping / DisableLineWrapping 开关自动换行（DECAWM）。
func EnableLineWrapping()  { writeToStdout("\x1b[?7h") }
func DisableLineWrapping() { writeToStdout("\x1b[?7l") }

// ShouldDisableLineWrapping 报告是否应关闭自动换行。
//
// 备用缓冲区激活时自动换行要保持关闭；在把歧义宽度字符渲染成两格的终端上也要关闭：
// Ink 把右边框画在最后一列，两格宽的字符会软换行并在每次渲染留下上一帧的残影。
func ShouldDisableLineWrapping(useAlternateBuffer bool, ambiguousCharactersWide bool) bool {
	return useAlternateBuffer || ambiguousCharactersWide
}
