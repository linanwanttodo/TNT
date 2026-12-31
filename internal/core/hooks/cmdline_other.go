//go:build !windows

// 文件说明：非 Windows 平台不需要原始命令行处理。
package hooks

import "os/exec"

// setVerbatimCommandLine 在非 Windows 平台为空操作。
func setVerbatimCommandLine(cmd *exec.Cmd, shell string, args []string) {}
