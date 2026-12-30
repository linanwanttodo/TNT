// 管理类命令（/context、/permissions、/config、/memory、/hooks、/agents）的共享依赖：
// cwd/homeDir 可注入，测试对 fixture 目录树运行而不是碰操作者的 home。
//
// 来源：extensions/cli/src/ui/commands/handlers/managementHelpers.ts
package handlers

import (
	"os"
	"path/filepath"
	"strings"
)

// ManagementDeps 是管理命令的共享依赖（对应 TS ManagementDeps）。
type ManagementDeps struct {
	Cwd     string
	HomeDir string
}

// CwdOf 返回命令运行目录；未注入时取进程 cwd。
func CwdOf(deps ManagementDeps) string {
	if deps.Cwd != "" {
		return deps.Cwd
	}
	cwd, _ := os.Getwd()
	return cwd
}

// LayerLabel 按设置文件在优先级列表里的位置给出来源层标签。
func LayerLabel(file, cwd string) string {
	if strings.Contains(file, string(filepath.Separator)+".claude"+string(filepath.Separator)) {
		if strings.HasPrefix(file, cwd) {
			return "project (.claude, read-only)"
		}
		return "user (.claude, read-only)"
	}
	if strings.HasPrefix(file, cwd) {
		if strings.Contains(file, "settings.local.json") {
			return "project-local"
		}
		return "project"
	}
	return "user"
}
