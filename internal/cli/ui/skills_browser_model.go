// 技能面板的纯模型：把已加载技能映射成行并按关键词过滤。
//
// 来源：extensions/cli/src/ui/skillsBrowserModel.ts
package ui

import (
	"sort"
	"strings"

	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// SkillsBrowserSnapshot 是技能面板的数据快照。
type SkillsBrowserSnapshot struct {
	Skills      []coreutils.Skill
	Diagnostics []coreutils.SkillDiagnostic
}

// ToSkillRows 把技能转成展示行并按名称排序。
// 复用包内已有的 SkillRow 类型；函数名导出以便调用方与测试使用。
func ToSkillRows(skills []coreutils.Skill) []SkillRow {
	rows := make([]SkillRow, 0, len(skills))
	for _, skill := range skills {
		group := skill.Group
		if group == "" {
			group = "workspace"
		}
		enabled := true
		if skill.Enabled != nil {
			enabled = *skill.Enabled
		}
		rows = append(rows, SkillRow{
			Name:         skill.Name,
			Description:  skill.Description,
			Group:        group,
			Path:         skill.Path,
			Enabled:      enabled,
			ExplicitOnly: skill.DisableModelInvocation,
			AbsolutePath: skill.AbsolutePath,
		})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return strings.ToLower(rows[i].Name) < strings.ToLower(rows[j].Name)
	})
	return rows
}

// FilterSkillRows 按查询关键词过滤技能行（名称/描述/分组/路径，大小写不敏感）。
func FilterSkillRows(rows []SkillRow, query string) []SkillRow {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		out := make([]SkillRow, len(rows))
		copy(out, rows)
		return out
	}
	out := make([]SkillRow, 0, len(rows))
	for _, row := range rows {
		if strings.Contains(strings.ToLower(row.Name), needle) ||
			strings.Contains(strings.ToLower(row.Description), needle) ||
			strings.Contains(strings.ToLower(row.Group), needle) ||
			strings.Contains(strings.ToLower(row.Path), needle) {
			out = append(out, row)
		}
	}
	return out
}
