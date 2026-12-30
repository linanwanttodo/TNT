// markdown 技能的启用/禁用状态（统一 settings.json 的 skills.disabled）。
//
// 来源：core/utils/skillsState.ts
package utils

import "path/filepath"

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

// IsSkillEnabled 判断绝对路径对应的技能是否启用。
func IsSkillEnabled(absoluteSkillFile string) bool {
	key := absoluteSkillFile
	if resolved, err := filepath.Abs(absoluteSkillFile); err == nil {
		key = resolved
	}
	for _, disabled := range readDisabledSkills() {
		if disabled == key {
			return false
		}
	}
	return true
}

// SetSkillEnabled 启用或禁用某个技能（按解析后的绝对路径记录）。
func SetSkillEnabled(absoluteSkillFile string, enabled bool) {
	key := absoluteSkillFile
	if resolved, err := filepath.Abs(absoluteSkillFile); err == nil {
		key = resolved
	}
	disabled := readDisabledSkills()
	seen := map[string]bool{}
	next := make([]string, 0, len(disabled)+1)
	for _, entry := range disabled {
		if seen[entry] {
			continue
		}
		seen[entry] = true
		if enabled && entry == key {
			continue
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
