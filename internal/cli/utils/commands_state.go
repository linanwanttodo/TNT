// 记录操作者关闭了哪些 markdown 提示命令，存放在统一设置的 commands.disabled 下
// （旧的 commands-state.json 已退役）。
//
// 来源：extensions/cli/src/utils/commandsState.ts
package utils

import (
	"path/filepath"

	"github.com/linanwanttodo/TNT/internal/core/config"
)

// maxCommandEntries 限制 disabled 列表长度，只保留最近的条目。
const maxCommandEntries = 1000

func readDisabledCommands() []string {
	section, ok := config.ReadSettingsSection("commands")
	if !ok {
		return nil
	}
	obj, ok := section.(map[string]any)
	if !ok {
		return nil
	}
	entries, ok := obj["disabled"].([]any)
	if !ok {
		return nil
	}
	disabled := make([]string, 0, len(entries))
	for _, entry := range entries {
		if text, ok := entry.(string); ok {
			disabled = append(disabled, text)
		}
	}
	return disabled
}

// IsCommandEnabled 报告指定命令文件是否启用（绝对路径比较）。
func IsCommandEnabled(absoluteCommandFile string) bool {
	key, err := filepath.Abs(absoluteCommandFile)
	if err != nil {
		key = absoluteCommandFile
	}
	for _, entry := range readDisabledCommands() {
		if entry == key {
			return false
		}
	}
	return true
}

// SetCommandEnabled 启用或禁用指定命令文件，并把列表写回统一设置。
func SetCommandEnabled(absoluteCommandFile string, enabled bool) {
	key, err := filepath.Abs(absoluteCommandFile)
	if err != nil {
		key = absoluteCommandFile
	}

	disabled := readDisabledCommands()
	next := make([]string, 0, len(disabled)+1)
	seen := false
	for _, entry := range disabled {
		if entry == key {
			seen = true
			if !enabled {
				next = append(next, entry)
			}
			continue
		}
		next = append(next, entry)
	}
	if !enabled && !seen {
		next = append(next, key)
	}
	if len(next) > maxCommandEntries {
		next = next[len(next)-maxCommandEntries:]
	}

	config.WriteSettingsSection("commands", map[string]any{
		"disabled": next,
	})
}
