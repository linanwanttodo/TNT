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

	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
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
		return "\x1b]9;" + uiutils.SanitizeTerminalText(text) + "\a", true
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
