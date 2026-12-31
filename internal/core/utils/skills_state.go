// markdown 技能的启用/禁用状态（统一 settings.json 的 skills.disabled）。
//
// 来源：core/utils/skillsState.ts
package utils

import (
	"path/filepath"
	"runtime"
	"strings"
)

const maxDisabledSkillEntries = 1000

func readDisabledSkills() []string {
	section := readSettingsSectionLocal("skills")
	raw, ok := section["disabled"]
	if !ok {
		return []string{}
	}
	list, ok := raw.([]any)
	if !ok {
		return []string{}
	}
	disabled := make([]string, 0, len(list))
	for _, entry := range list {
		if s, ok := entry.(string); ok {
			disabled = append(disabled, s)
		}
	}
	return disabled
}

// skillStateKey 把技能路径归一成可比较的键（绝对路径 + 解析符号链接/Windows 短路径）。
func skillStateKey(absoluteSkillFile string) string {
	key := absoluteSkillFile
	if resolved, err := filepath.Abs(absoluteSkillFile); err == nil {
		key = resolved
	}
	if resolved, err := filepath.EvalSymlinks(key); err == nil {
		key = resolved
	}
	return key
}

// sameSkillPath 比较两个归一后的路径；Windows 上文件名大小写不敏感。
func sameSkillPath(a, b string) bool {
	if a == b {
		return true
	}
	return runtime.GOOS == "windows" && strings.EqualFold(a, b)
}

// IsSkillEnabled 判断绝对路径对应的技能是否启用。
func IsSkillEnabled(absoluteSkillFile string) bool {
	key := skillStateKey(absoluteSkillFile)
	for _, disabled := range readDisabledSkills() {
		if sameSkillPath(disabled, key) || sameSkillPath(skillStateKey(disabled), key) {
			return false
		}
	}
	return true
}

// SetSkillEnabled 启用或禁用某个技能（按解析后的绝对路径记录）。
func SetSkillEnabled(absoluteSkillFile string, enabled bool) {
	key := skillStateKey(absoluteSkillFile)
	disabled := readDisabledSkills()
	seen := map[string]bool{}
	next := make([]string, 0, len(disabled)+1)
	for _, entry := range disabled {
		if seen[entry] {
			continue
		}
		seen[entry] = true
		if sameSkillPath(entry, key) || sameSkillPath(skillStateKey(entry), key) {
			if enabled {
				continue
			}
			// 已存在同义路径的禁用项时保留原值，避免重复写入。
			seen[key] = true
		}
		next = append(next, entry)
	}
	if !enabled && !seen[key] {
		next = append(next, key)
	}
	if len(next) > maxDisabledSkillEntries {
		next = next[len(next)-maxDisabledSkillEntries:]
	}
	values := make([]any, len(next))
	for i, entry := range next {
		values[i] = entry
	}
	writeSettingsSectionLocal("skills", map[string]any{"disabled": values})
}
