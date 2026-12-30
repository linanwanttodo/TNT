// 读取技能工具定义（动态生成）：把当前可用技能目录渲染进工具描述。
// 来源：core/tools/definitions/readSkill.ts
package definitions

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config/markdown"
)

// ReadSkillTool 对应 TS 的 readSkillTool（GetTool）。
var ReadSkillTool core.GetTool = func(params core.ConfigDependentToolParams) (core.Tool, error) {
	skills, _ := markdown.LoadMarkdownSkills(context.Background(), params.IDE)
	catalogEntries := make([]markdown.SkillCatalogEntry, 0, len(skills))
	for _, skill := range skills {
		catalogEntries = append(catalogEntries, markdown.SkillCatalogEntry{
			Name:             skill.Name,
			Description:      skill.Description,
			Group:            skill.Group,
			GroupDescription: skill.GroupDescription,
		})
	}
	grouped := markdown.ShouldGroupSkills(catalogEntries, markdown.SkillGroupsEnabled(nil))
	catalog := markdown.RenderSkillCatalog(
		catalogEntries,
		grouped,
		"Call this tool with `group` set to a group name to see that group's skill descriptions, then call it again with `skillName` to read the chosen skill. Expand a group only when its summary or member names match the task.",
	)
	return core.Tool{
		Type:         "function",
		DisplayTitle: "Read Skill",
		WouldLikeTo:  "read skill {{{ skillName }}}",
		IsCurrently:  "reading skill {{{ skillName }}}",
		HasAlready:   "read skill {{{ skillName }}}",
		Readonly:     true,
		IsInstant:    true,
		Group:        BuiltInGroupName,
		Function: core.ToolFunction{
			Name:        BuiltInToolNames.ReadSkill,
			Description: "\nUse this tool to read the content of a skill by its name. Skills contain detailed instructions for specific tasks. The skill name should match one of the available skills listed below: " + catalog,
			Parameters: map[string]any{
				"type": "object",
				"anyOf": []any{
					map[string]any{"required": []any{"skillName"}},
					map[string]any{"required": []any{"group"}},
				},
				"properties": map[string]any{
					"skillName": map[string]any{
						"type":        "string",
						"description": "The name of the skill to read. This should match the name from the available skills. Provide either skillName or group, not both.",
					},
					"group": map[string]any{
						"type":        "string",
						"description": "Name of a skill group from the catalog. Returns the full descriptions of that group's skills so one can be chosen by skillName.",
					},
				},
			},
		},
	}, nil
}
