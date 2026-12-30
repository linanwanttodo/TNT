// Shell 命令构造：WSL 检测、超时解析、Windows PowerShell 退出码传播与各平台 shell 参数。
// 来源：core/tools/shellCommand.ts
package tools

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// IsRunningInWsl 判断是否运行在 Linux 下的 WSL（Windows Subsystem for Linux）。
func IsRunningInWsl() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	if os.Getenv("WSL_DISTRO_NAME") != "" {
		return true
	}
	procVersion, err := os.ReadFile("/proc/version")
	if err != nil {
		return false
	}
	text := strings.ToLower(string(procVersion))
	return strings.Contains(text, "microsoft") || strings.Contains(text, "wsl")
}

// ResolveBashTimeoutMs 返回 shell 模式的超时毫秒数：默认 180 秒无输出，调用方传入时
// 限制在 [1, 600] 秒；测试环境下 TEST_TERMINAL_TIMEOUT 可覆盖默认值。
func ResolveBashTimeoutMs(timeout *float64) int64 {
	timeoutMs := int64(180000)
	if timeout != nil && !math.IsNaN(*timeout) && !math.IsInf(*timeout, 0) {
		capped := math.Max(1, math.Min(*timeout, 600))
		timeoutMs = int64(capped * 1000)
	} else if os.Getenv("NODE_ENV") == "test" && os.Getenv("TEST_TERMINAL_TIMEOUT") != "" {
		if parsed, err := strconv.ParseInt(strings.TrimSpace(os.Getenv("TEST_TERMINAL_TIMEOUT")), 10, 64); err == nil {
			timeoutMs = parsed
		}
	}
	return timeoutMs
}

// WindowsCommandWithExitCode 在命令后追加一行把 PowerShell 的 $LASTEXITCODE 带出，
// 避免 Windows PowerShell 把失败的本机程序统一报成退出码 1。
func WindowsCommandWithExitCode(command string) string {
	return command + "\nif ($null -ne $LASTEXITCODE) { exit $LASTEXITCODE }"
}

// ShellCommand 是一个可直接传给 exec 的 shell 调用。
type ShellCommand struct {
	Shell string
	Args  []string
}

// GetShellCommand 返回当前平台的 shell 调用：Unix/macOS 登录 shell，WSL 同 Unix，Windows 用 PowerShell。
// 信任模型：command 就是模型/用户要执行的终端命令，以固定 shell 二进制的数组形式传入，
// shell 只会看到这一条命令。
func GetShellCommand(command string) ShellCommand {
	if runtime.GOOS == "win32" {
		return ShellCommand{
			Shell: "powershell.exe",
			Args: []string{
				"-NoLogo",
				"-ExecutionPolicy",
				"Bypass",
				"-Command",
				WindowsCommandWithExitCode(command),
			},
		}
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
	}
	return ShellCommand{Shell: shell, Args: []string{"-l", "-c", command}}
}

// shellBasename 供内部与测试判断 shell 类型。
func shellBasename(shell string) string {
	return filepath.Base(shell)
}
