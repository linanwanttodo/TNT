// 回合结束时的终端侧通知标记（不执行外部程序，只用终端转义序列）。
//
// A terminal-side "the turn is done" marker, for the terminal that shows one.
//
// This is not the `notify` command in settings, which runs a program; it is the
// escape sequence a terminal emulator turns into its own notification, so it
// needs nothing installed. It is off unless asked for (`TNT_NOTIFY`), because a
// bell on every turn is noise, and it stays quiet for a turn that ended so fast
// the reader never left the window - which is what the duration gate is for.
//
// 来源：extensions/cli/src/ui/notify.ts
package ui

import (
	"os"
	"strings"
)

// NotifyMode 是通知方式。
type NotifyMode string

const (
	NotifyOff  NotifyMode = "off"
	NotifyBell NotifyMode = "bell"
	NotifyOSC9 NotifyMode = "osc9"
)

// NotifyMinMS 是通知的最短回合时长：短于此从不通知，十秒内没人会离开窗口。
const NotifyMinMS = 10_000

// NotifyModeFor 解析 TNT_NOTIFY；env 为 nil 时读进程环境变量。
func NotifyModeFor(env map[string]string) NotifyMode {
	raw := ""
	if env == nil {
		raw = os.Getenv("TNT_NOTIFY")
	} else {
		raw = env["TNT_NOTIFY"]
	}
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "bell" {
		return NotifyBell
	}
	if raw == "1" || raw == "on" || raw == "osc9" {
		return NotifyOSC9
	}
	return NotifyOff
}

// NotifySequence 返回该模式对应的转义序列；off 时 ok 为 false。
func NotifySequence(mode NotifyMode, text string) (string, bool) {
	if mode == NotifyBell {
		return "\a", true
	}
	if mode == NotifyOSC9 {
		// 文本放进 OSC 字符串：提前结束 OSC 的字节会把整行余下内容交给终端当控制序列。
		return "\x1b]9;" + sanitizeNotifyText(text) + "\a", true
	}
	return "", false
}

// NotifyTurnOptions 是 NotifyTurnComplete 的入参。
type NotifyTurnOptions struct {
	Mode      NotifyMode
	ElapsedMs int64
	Text      string
	// Write 省略时写到 os.Stdout。
	Write func(string)
}

// NotifyTurnComplete 在回合够长且开启通知时写出一次通知序列。
func NotifyTurnComplete(options NotifyTurnOptions) bool {
	mode := options.Mode
	if mode == "" {
		mode = NotifyModeFor(nil)
	}
	if mode == NotifyOff || options.ElapsedMs < NotifyMinMS {
		return false
	}
	sequence, ok := NotifySequence(mode, options.Text)
	if !ok {
		return false
	}
	write := options.Write
	if write == nil {
		write = func(value string) { os.Stdout.WriteString(value) }
	}
	write(sequence)
	return true
}

// sanitizeNotifyText 剥离会命令终端的控制序列，保留换行、制表符与 SGR 颜色。
//
// shortcut: 与 extensions/cli/src/ui/utils/terminalTextSafety.ts 的 sanitizeTerminalText 同逻辑的内联副本，
// 待 19 批的 internal/cli/ui/utils.SanitizeTerminalText 落盘后改为复用。
func sanitizeNotifyText(text string) string {
	const (
		codeEscape  = 0x1b
		codeBell    = 0x07
		codeNewline = 0x0a
		codeTab     = 0x09
		codeDelete  = 0x7f
	)
	isCsiParameter := func(code byte) bool { return code >= 0x30 && code <= 0x3f }
	isCsiIntermediate := func(code byte) bool { return code >= 0x20 && code <= 0x2f }

	length := len(text)
	var out strings.Builder
	consumeEscape := func(start int) int {
		if start+1 >= length {
			return length
		}
		kind := text[start+1]
		if kind == '[' {
			index := start + 2
			for index < length && isCsiParameter(text[index]) {
				index++
			}
			for index < length && isCsiIntermediate(text[index]) {
				index++
			}
			if index >= length {
				return length
			}
			// 只有 SGR（m）改变外观；其他终结字节都在命令终端。
			if text[index] == 'm' {
				out.WriteString(text[start : index+1])
			}
			return index + 1
		}
		if kind == ']' || kind == 'P' || kind == '_' || kind == '^' || kind == 'X' {
			index := start + 2
			for index < length {
				if text[index] == codeBell {
					return index + 1
				}
				if text[index] == codeEscape {
					if index+1 < length && text[index+1] == '\\' {
						return index + 2
					}
					return length
				}
				index++
			}
			return length
		}
		if kind == '(' || kind == ')' || kind == '#' || kind == '%' {
			return uiMinInt(start+3, length)
		}
		return start + 2
	}

	index := 0
	for index < length {
		code := text[index]
		if code == codeEscape {
			index = consumeEscape(index)
			continue
		}
		if code == codeNewline || code == codeTab {
			out.WriteByte(code)
			index++
			continue
		}
		// 其他 C0 控制符与 DEL：退格或回车会改写读者所见，不是工具想展示的数据。
		if code < 0x20 || code == codeDelete {
			index++
			continue
		}
		out.WriteByte(code)
		index++
	}
	return out.String()
}

func uiMinInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
