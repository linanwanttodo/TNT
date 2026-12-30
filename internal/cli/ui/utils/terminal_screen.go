// 聊天界面默认独占整屏：启动时进入备用缓冲区，退出后恢复启动前的 shell 内容。
// 设置 TNT_ALT_SCREEN=0 可退回终端普通缓冲区，便于调试。
// 来源：extensions/cli/src/ui/utils/terminalScreen.ts
package utils

import (
	"os"
	"strings"
	"sync"
)

const (
	enterAltScreen = "\x1b[?1049h\x1b[H\x1b[2J"
	leaveAltScreen = "\x1b[?1049l"
)

var (
	altScreenMu sync.Mutex
	// altScreenEntered 记录当前是否已写入进入序列，避免重复进入/离开。
	altScreenEntered bool
)

// AlternateScreenEnabled 报告是否使用备用缓冲区；env 省略时读取进程环境。
func AlternateScreenEnabled(env ...map[string]string) bool {
	var value string
	if len(env) > 0 {
		value = env[0]["TNT_ALT_SCREEN"]
	} else {
		value = os.Getenv("TNT_ALT_SCREEN")
	}
	value = strings.ToLower(strings.TrimSpace(value))
	return !(value == "0" || value == "false" || value == "off")
}

// EnterAlternateScreen 进入备用缓冲区（仅在 stdout 是终端时写出，重复调用无副作用）。
//
// 说明：TS 版本额外用 process.once("exit") 兜底；Go 没有进程退出钩子，
// 且 TUI 已自带两段式退出与卸载路径（ui.go 的 restoreAndUnmount 会调用 LeaveAlternateScreen），
// 这里不再安装会与宿主信号处理冲突的全局 handler。
func EnterAlternateScreen() {
	altScreenMu.Lock()
	defer altScreenMu.Unlock()
	if altScreenEntered {
		return
	}
	writeToStdout(enterAltScreen)
	altScreenEntered = true
}

// LeaveAlternateScreen 离开备用缓冲区（尚未进入时为空操作）。
func LeaveAlternateScreen() {
	altScreenMu.Lock()
	defer altScreenMu.Unlock()
	if !altScreenEntered {
		return
	}
	writeToStdout(leaveAltScreen)
	altScreenEntered = false
}
