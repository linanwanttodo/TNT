// 受 headless 开关约束的控制台输出包装，以及带颜色的 loggers。
//
// 来源：core/utils/console.ts
package utils

import (
	"fmt"
	"os"
	"sync"
	"sync/atomic"

	"golang.org/x/term"
)

var headlessMode atomic.Bool

// ConfigureLogger 配置控制台包装的 headless 模式。
func ConfigureLogger(headless bool) {
	headlessMode.Store(headless)
}

// IsLoggingEnabled 判断当前是否允许输出；headless 下除非显式强制。
func IsLoggingEnabled(forceEnable bool) bool {
	return !headlessMode.Load() || forceEnable
}

var (
	consoleMu         sync.RWMutex
	consoleInfoOutput = func(message any) { fmt.Fprintln(os.Stdout, message) }
	consoleErrorOut   = func(message any) { fmt.Fprintln(os.Stderr, message) }
	consoleWarnOut    = func(message any) { fmt.Fprintln(os.Stderr, message) }
	savedInfoOutput   func(any)
)

func forceFlag(forceLog []bool, fallback bool) bool {
	if len(forceLog) > 0 {
		return forceLog[0]
	}
	return fallback
}

// Log 对应 console.info，尊重 headless 模式；forceLog=true 时无头也输出。
func Log(message any, forceLog ...bool) {
	if IsLoggingEnabled(forceFlag(forceLog, false)) {
		consoleMu.RLock()
		out := consoleInfoOutput
		consoleMu.RUnlock()
		out(message)
	}
}

// Error 对应 console.error；错误通常重要，默认 forceLog=true。
func Error(message any, forceLog ...bool) {
	if IsLoggingEnabled(forceFlag(forceLog, true)) {
		consoleMu.RLock()
		out := consoleErrorOut
		consoleMu.RUnlock()
		out(message)
	}
}

// Info 等同于 Log（对应 console.info）。
func Info(message any, forceLog ...bool) {
	Log(message, forceLog...)
}

// Warn 对应 console.warn，默认 forceLog=false。
func Warn(message any, forceLog ...bool) {
	if IsLoggingEnabled(forceFlag(forceLog, false)) {
		consoleMu.RLock()
		out := consoleWarnOut
		consoleMu.RUnlock()
		out(message)
	}
}

func colorEnabled() bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	return term.IsTerminal(int(os.Stdout.Fd()))
}

func colorize(code, message string) string {
	if !colorEnabled() {
		return message
	}
	return "\x1b[" + code + "m" + message + "\x1b[0m"
}

func green(message string) string  { return colorize("32", message) }
func blue(message string) string   { return colorize("34", message) }
func yellow(message string) string { return colorize("33", message) }
func red(message string) string    { return colorize("31", message) }
func gray(message string) string   { return colorize("90", message) }

// ColoredLoggers 是带颜色的日志辅助集合（对应 TS 的 loggers 对象）。
type ColoredLoggers struct{}

// Loggers 是进程级带颜色日志辅助。
var Loggers ColoredLoggers

// Success 输出绿色成功日志。
func (ColoredLoggers) Success(message string, forceLog ...bool) {
	Log(green(message), forceLog...)
}

// Info 输出蓝色信息日志。
func (ColoredLoggers) Info(message string, forceLog ...bool) {
	Log(blue(message), forceLog...)
}

// Warning 输出黄色警告日志。
func (ColoredLoggers) Warning(message string, forceLog ...bool) {
	Log(yellow(message), forceLog...)
}

// Error 输出红色错误日志，默认强制输出。
func (ColoredLoggers) Error(message string, forceLog ...bool) {
	Error(red(message), forceFlag(forceLog, true))
}

// Debug 输出灰色调试日志。
func (ColoredLoggers) Debug(message string, forceLog ...bool) {
	Log(gray(message), forceLog...)
}

// Command 始终输出命令输出。
func (ColoredLoggers) Command(message string) {
	Log(message, true)
}

// SuppressConsoleInfo 在 headless 模式下静音 Info 输出；
// 供入口点之外的代码路径使用（对应 TS 覆盖 console.info 的做法）。
func SuppressConsoleInfo(headless bool) {
	if !headless {
		return
	}
	consoleMu.Lock()
	defer consoleMu.Unlock()
	if savedInfoOutput == nil {
		savedInfoOutput = consoleInfoOutput
	}
	consoleInfoOutput = func(any) {}
}

// RestoreConsoleInfo 恢复被 SuppressConsoleInfo 静音的 Info 输出。
func RestoreConsoleInfo() {
	consoleMu.Lock()
	defer consoleMu.Unlock()
	if savedInfoOutput != nil {
		consoleInfoOutput = savedInfoOutput
		savedInfoOutput = nil
	}
}

// DescribeColorMode 供诊断输出：当前是否输出 ANSI 颜色。
func DescribeColorMode() string {
	if colorEnabled() {
		return "color"
	}
	return "plain"
}
