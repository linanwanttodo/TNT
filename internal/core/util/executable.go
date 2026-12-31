// 可执行文件解析：像 shell 一样按显式路径或 PATH 查找命令。
//
// 来源：core/util/executable.ts
package util

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var windowsExecutableExtensions = []string{".exe", ".cmd", ".bat", ".com"}

// isExecutableFile 报告 file 是否为普通文件且（非 Windows 时）带可执行位。
func isExecutableFile(file, platform string) bool {
	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if platform == "win32" || platform == "windows" {
		return true
	}
	// 用权限位代替 access(X_OK)，避免 unix/windows 平台分支。
	return info.Mode()&0o111 != 0
}

// FindExecutable 解析命令的绝对路径；pathEnv/platform 为空时取进程环境与当前系统。
// 找不到时返回 nil（对应 TS 的 null）。
func FindExecutable(command, pathEnv, platform string) *string {
	if command == "" {
		return nil
	}
	if pathEnv == "" {
		pathEnv = os.Getenv("PATH")
	}
	if platform == "" {
		platform = runtime.GOOS
	}
	if strings.ContainsAny(command, `/\`) {
		resolved, err := filepath.Abs(command)
		if err != nil {
			resolved = command
		}
		if isExecutableFile(resolved, platform) {
			return &resolved
		}
		return nil
	}

	var suffixes []string
	if platform == "win32" || platform == "windows" {
		if filepath.Ext(command) != "" {
			suffixes = []string{""}
		} else {
			suffixes = append(append([]string{}, windowsExecutableExtensions...), "")
		}
	} else {
		suffixes = []string{""}
	}

	for _, dir := range strings.Split(pathEnv, string(os.PathListSeparator)) {
		if dir == "" {
			continue
		}
		for _, suffix := range suffixes {
			candidate := filepath.Join(dir, command+suffix)
			if isExecutableFile(candidate, platform) {
				return &candidate
			}
		}
	}
	return nil
}
