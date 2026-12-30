// 散落的 *-state.json 开关的读写：它们的开关在统一设置
// <globalDir>/settings.json 的用户层中（memory/commands/skills/subagents）。
//
// 损坏的 settings.json 返回 nil：读者回退默认值，写者必须拒绝覆盖用户（可修复的）文件。
//
// 来源：core/config/settingsState.ts
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

var settingsStateMigrationOnce sync.Once

func ensureSettingsStateMigrated() {
	settingsStateMigrationOnce.Do(func() {
		if os.Getenv("TNT_DISABLE_SETTINGS_MIGRATION") == "1" {
			return
		}
		// 统一设置迁移（core/settings/migration.ts，属 03.3）尚未落盘；
		// 迁移失败不应影响开关读取，默认值照常生效。
	})
}

func settingsStateFile() string {
	return filepath.Join(util.GlobalDir(""), "settings.json")
}

// readUserSettingsState 读取用户 settings.json：缺失返回空 map；损坏或根非对象返回 nil。
func readUserSettingsState() map[string]any {
	ensureSettingsStateMigrated()
	raw, err := os.ReadFile(settingsStateFile())
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]any{}
		}
		return nil
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}
	obj, ok := parsed.(map[string]any)
	if !ok {
		return nil
	}
	return obj
}

// ReadSettingsSection 读取 settings.json 的一个顶层 section。
// 第二个返回值对应 TS 的 `T | undefined`（缺失/损坏返回 false）。
func ReadSettingsSection(key string) (any, bool) {
	settings := readUserSettingsState()
	if settings == nil {
		return nil, false
	}
	value, ok := settings[key]
	return value, ok
}

// WriteSettingsSection 写回 settings.json 的顶层 section；损坏文件会被拒绝覆盖。
func WriteSettingsSection(key string, value any) {
	settings := readUserSettingsState()
	if settings == nil {
		fmt.Fprintln(os.Stderr, i18n.T("settings.malformedFileRefuse", map[string]any{"path": settingsStateFile()}))
		return
	}
	settings[key] = value
	file := settingsStateFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return
	}
	encoded, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return
	}
	if err := util.WriteFileAtomically(file, string(encoded)+"\n"); err != nil {
		// 开关是尽力而为：只读 home 保留默认值。
		return
	}
}
