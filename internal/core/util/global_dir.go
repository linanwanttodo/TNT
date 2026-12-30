// 全局状态目录：settings、sessions、rules、permissions 的统一根目录。
//
// 来源：core/util/globalDir.ts
package util

import (
	"os"
	"path/filepath"
)

// GlobalDirOverride 返回 TNT_GLOBAL_DIR 覆盖值；未设置时返回空串。
func GlobalDirOverride() string {
	return os.Getenv("TNT_GLOBAL_DIR")
}

// GlobalDir 返回全局目录：TNT_GLOBAL_DIR 优先，否则 <home>/.tnt。
// home 为空时使用当前用户主目录。
func GlobalDir(home string) string {
	if override := GlobalDirOverride(); override != "" {
		return override
	}
	if home == "" {
		if detected, err := os.UserHomeDir(); err == nil {
			home = detected
		}
	}
	return filepath.Join(home, ".tnt")
}
