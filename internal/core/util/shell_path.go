// 从用户登录 shell 读取 PATH：用于 SSH/远程场景拿完整的用户环境。
//
// 来源：core/util/shellPath.ts
package util

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// loginSnippet 是常量脚本；唯一动态输入 $SHELL 作为 execFile 的文件参数
// 以数组形式传入、不经 shell 解析，因此无法被注入。
const loginSnippet = `for f in ~/.zprofile ~/.zshrc ~/.bash_profile ~/.bashrc; do [ -f "$f" ] && source "$f" 2>/dev/null; done; echo $PATH`

// GetEnvPathFromUserShell 通过登录 shell 获取 PATH；失败或 Windows 主机（非 WSL 远程）
// 返回 nil。
func GetEnvPathFromUserShell(remoteName string) *string {
	isWindowsHostWithWSLRemote := runtime.GOOS == "windows" && remoteName == "wsl"
	if runtime.GOOS == "windows" && !isWindowsHostWithWSLRemote {
		return nil
	}
	userShell := os.Getenv("SHELL")
	if userShell == "" {
		return nil
	}
	cmd := exec.Command(userShell, "-l", "-c", loginSnippet)
	output, err := cmd.Output()
	if err != nil {
		fallback := os.Getenv("PATH")
		if fallback == "" {
			return nil
		}
		return &fallback
	}
	path := strings.TrimSpace(string(output))
	return &path
}
