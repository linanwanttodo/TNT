// 读取已安装技能：按技能名返回内容，或按分组列出组内技能。
// 来源：core/tools/implementations/readSkill.ts
package implementations

import (
	"context"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config/markdown"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func optionalStringArg(args map[string]any, argName string) string {
	value, ok := args[argName].(string)
	if !ok {
		return ""
	}
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	return trimmed
}

func skillCatalogEntries(skills []core.Skill) []markdown.SkillCatalogEntry {
	entries := make([]markdown.SkillCatalogEntry, 0, len(skills))
	for _, skill := range skills {
		entries = append(entries, markdown.SkillCatalogEntry{
			Name:             skill.Name,
			Description:      skill.Description,
			Group:            skill.Group,
			GroupDescription: skill.GroupDescription,
		})
	}
	return entries
}

// ReadSkillImpl 是 read_skill 工具的实现。
func ReadSkillImpl(ctx context.Context, args map[string]any, extras core.ToolExtras) ([]core.ContextItem, error) {
	skillName := optionalStringArg(args, "skillName")
	group := optionalStringArg(args, "group")

	if (skillName != "") == (group != "") {
		why := "neither skillName nor group was passed"
		if skillName != "" {
			why = "both skillName and group were passed"
		}
		return nil, util.NewTntError(
			util.TntErrorReasonInvalidToolArgs,
			implFormatToolError(
				"ReadSkill needs exactly one of `skillName` or `group`",
				why,
				"pass skillName from the available skills, or a group to list its skills",
			),
		)
	}

	skills, _ := markdown.LoadMarkdownSkills(ctx, extras.IDE)

	if group != "" {
		entries := skillCatalogEntries(skills)
		expansion, ok := markdown.RenderSkillGroupExpansion(entries, group)
		if !ok {
			groupNames := markdown.SkillGroupNames(entries)
			available := "none"
			if len(groupNames) > 0 {
				available = strings.Join(groupNames, ", ")
			}
			return nil, util.NewTntError(
				util.TntErrorReasonSkillNotFound,
				implFormatToolError(
					fmt.Sprintf("Skill group \"%s\" not found. Available groups: %s", group, available),
					"no installed skill group carries that name",
					"pass one of the listed group names, or a skillName instead",
				),
			)
		}
		return []core.ContextItem{{
			Name:        fmt.Sprintf("Skill group: %s", group),
			Description: fmt.Sprintf("Full descriptions of the skills in group \"%s\". Read the chosen skill by skillName.", group),
			Content:     expansion,
		}}, nil
	}

	var skill *core.Skill
	for i := range skills {
		if skills[i].Name == skillName {
			skill = &skills[i]
			break
		}
	}

	if skill == nil {
		names := make([]string, 0, len(skills))
		for _, s := range skills {
			names = append(names, s.Name)
		}
		available := strings.Join(names, ", ")
		if available == "" {
			available = "none"
		}
		return nil, util.NewTntError(
			util.TntErrorReasonSkillNotFound,
			implFormatToolError(
				fmt.Sprintf("Skill \"%s\" not found. Available skills: %s", skillName, available),
				"no installed skill carries that name",
				"pass one of the listed skill names as skillName, or a group to list its skills",
			),
		)
	}

	content := skill.Content
	if len(skill.Files) > 0 {
		content += fmt.Sprintf("\n\n## Supporting files\nSkill directory:\n%s\n\nUse the read file tool to access these files as needed.",
			strings.Join(skill.Files, "\n"))
	}

	return []core.ContextItem{{
		Name:        fmt.Sprintf("Skill: %s", skill.Name),
		Description: skill.Description,
		Content:     content,
		URI: &core.ContextItemUri{
			Type:  "file",
			Value: skill.Path,
		},
	}}, nil
}
