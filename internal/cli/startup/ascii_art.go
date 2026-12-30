// TNT 启动画面用的两行半块字符字标与版本号展示。
// 终端宽度不足 30 列时只显示版本号，避免字标被折行破坏。
//
// 来源：extensions/cli/src/startup/asciiArt.ts
package startup

import (
	"os"
	"strconv"

	"golang.org/x/term"

	corestartup "github.com/linanwanttodo/TNT/internal/core/startup"
)

// ANSI 颜色辅助：对应 chalk 的彩色文本（无 TTY 时由调用方按需关闭）。
func ansi(code, resetCode, text string) string {
	return "\x1b[" + code + "m" + text + "\x1b[" + resetCode + "m"
}

func blue(text string) string   { return ansi("34", "39", text) }
func dim(text string) string    { return ansi("2", "22", text) }
func white(text string) string  { return ansi("37", "39", text) }
func green(text string) string  { return ansi("32", "39", text) }
func red(text string) string    { return ansi("31", "39", text) }
func cyan(text string) string   { return ansi("36", "39", text) }
func gray(text string) string   { return ansi("90", "39", text) }
func yellow(text string) string { return ansi("33", "39", text) }

// TNTASCIIArt 是 “TNT” 的两行半块字符字标；每个字符代表一个像素列。
// 版本号跟在第一行右侧。
var TNTASCIIArt = blue("▀██▀ █▄ █ ▀██▀") + "  " + dim("v"+currentVersion()) + "\n" + blue(" ██  █ ▀█  ██")

// minWidthForASCIIArt 是完整显示字标所需的最小终端列数。
const minWidthForASCIIArt = 30

func currentVersion() string {
	return corestartup.GetVersion("")
}

// stdoutColumns 读取 stdout 的终端宽度，默认 80 列；测试可替换。
var stdoutColumns = func() int {
	// COLUMNS 环境变量覆盖只在真实终端宽度读取失败时兜底。
	if width, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && width > 0 {
		return width
	}
	if raw := os.Getenv("COLUMNS"); raw != "" {
		if width, err := strconv.Atoi(raw); err == nil && width > 0 {
			return width
		}
	}
	return 80
}

// GetDisplayableAsciiArt 在终端足够宽时返回字标，否则只返回版本号。
func GetDisplayableAsciiArt() string {
	if stdoutColumns() >= minWidthForASCIIArt {
		return TNTASCIIArt
	}
	return "v" + currentVersion()
}
