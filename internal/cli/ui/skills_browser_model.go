// 技能面板的数据模型：把技能列表转换成行并按键词过滤。
//
// 来源：extensions/cli/src/ui/skillsBrowserModel.ts
package ui

import (
	"sort"
	"strings"

	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// SkillRow 是技能面板的一行（对应 skillsBrowserModel.ts 的 SkillRow）。
type SkillRow struct {
	Name         string
	Description  string
	Group        string
	Path         string
	Enabled      bool
	ExplicitOnly bool
	AbsolutePath string
}

func toSkillRows(skills []coreutils.Skill) []SkillRow {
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

func filterSkillRows(rows []SkillRow, query string) []SkillRow {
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
