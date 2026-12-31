//go:build windows

// 文件说明：Windows 下把 hook 命令按原样命令行交给 cmd.exe，避免内嵌引号被转义。
package hooks

import (
	"os/exec"
	"strings"
	"syscall"
)

// setVerbatimCommandLine 使用原始命令行启动 cmd.exe，保证 verbatim 参数向量不被 Go 重新转义。
func setVerbatimCommandLine(cmd *exec.Cmd, shell string, args []string) {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, `"`+shell+`"`)
	parts = append(parts, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: strings.Join(parts, " ")}
}
