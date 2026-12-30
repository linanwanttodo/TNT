// Shell 参数与仓库 URL 的注入防护工具。
//
// 来源：core/util/sanitization.ts
package util

import (
	"regexp"
	"strings"
)

var safeShellArgRe = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// SanitizeShellArgument 把参数安全地拼进 shell 命令：安全字符原样返回，
// 其余用 POSIX 单引号包裹并转义内部单引号（等价 shell-quote 的 quote([arg])）。
func SanitizeShellArgument(arg string) string {
	if arg != "" && safeShellArgRe.MatchString(arg) {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

// ValidateGitHubRepoURL 拒绝路径穿越与 shell 元字符；不校验完整 URL 结构。
func ValidateGitHubRepoURL(repoName string) bool {
	if repoName == "" {
		return false
	}
	trimmed := strings.TrimSpace(repoName)
	if trimmed == "" {
		return false
	}
	if strings.Contains(trimmed, "..") {
		return false
	}
	for _, char := range []string{";", "&", "|", "$", "`", "\n", "\r", "<", ">"} {
		if strings.Contains(trimmed, char) {
			return false
		}
	}
	return true
}
