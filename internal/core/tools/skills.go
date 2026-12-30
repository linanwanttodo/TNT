// Skills 工具：按名称读取已安装技能或展开技能分组，目录决定模型可自动选择的技能。
// 来源：core/tools/skills.ts
package tools

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/config/markdown"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// SKILLS_INTRO 是模型在选择技能调用时读到的规则。
const SKILLS_INTRO = `Read a listed skill when you choose its procedure for a matching task, or the user requests it. Calling no skill is valid; a greeting, identity question or simple fact does not require one.
After selecting a skill, read its instructions before applying the procedure. Skills do not create unrelated work or override the user's scope and applicable project rules. Never invent a skill name.
Reuse a skill already read while its content remains in context. When it references supporting files needed for the task, open them with Read.`

// skillCatalogContextWindowHook 由宿主注入当前模型的上下文窗口（tokens），
// 让技能目录预算跟随模型大小；未注入时用 200k 兜底。
var skillCatalogContextWindowHook func() int

// SetSkillCatalogContextWindowHook 注入上下文窗口来源。
func SetSkillCatalogContextWindowHook(hook func() int) {
	skillCatalogContextWindowHook = hook
}

// SKILLS_TOOL_META 是 Skills 工具元数据；readonly=true，策略覆盖守卫依赖此标志。
var SKILLS_TOOL_META = Tool{
	Name:          "Skills",
	DisplayName:   "Skills",
	Description:   SKILLS_INTRO,
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Parameters: ToolParametersSchema{
		Type:  "object",
		AnyOf: []ToolParametersAnyOfEntry{{Required: []string{"skill_name"}}, {Required: []string{"group"}}},
		Properties: map[string]ParameterSchema{
			"skill_name": {
				Type:        "string",
				Description: "The name of the skill to read. This should match the name from the available skills. Provide either skill_name or group, not both.",
			},
			"group": {
				Type:        "string",
				Description: "Name of a skill group from the catalog. Returns the full descriptions of that group's skills so one can be chosen by skill_name.",
			},
		},
	},
	Run: func(args map[string]any, ctx *ToolRunContext) (ToolRunResult, error) {
		return "", nil
	},
}

func skillCatalogEntries(skills []utils.Skill) []markdown.SkillCatalogEntry {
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

// renderCatalog 生成工具描述里的技能目录部分；installed 计数所有已启用技能。
func renderCatalog(catalog []utils.Skill, installed int) string {
	if len(catalog) == 0 {
		if installed == 0 {
			return "No skills are installed for this workspace, so there is nothing for this tool to read."
		}
		return "No skill is offered for automatic selection: every installed skill sets disable-model-invocation and runs only when the user asks for it by name."
	}
	entries := skillCatalogEntries(catalog)
	grouped := markdown.ShouldGroupSkills(entries, markdown.SkillGroupsEnabled(nil))
	tokens := 0
	if skillCatalogContextWindowHook != nil {
		tokens = skillCatalogContextWindowHook()
	}
	budget := markdown.SkillCatalogBudgetChars(tokens)
	return markdown.RenderSkillCatalogWithBudget(entries, grouped,
		"Call this tool with `group` set to a group name to see that group's skill descriptions, then call it again with `skill_name` to read the chosen skill. Expand a group only when its summary or member names match the task.", budget)
}

// SkillsTool 返回按当前已加载技能构建的 Skills 工具。
func SkillsTool() Tool {
	result := utils.LoadMarkdownSkills()
	allSkills := result.Skills
	// 按名称点名读取时可用任何已启用技能；disable-model-invocation 只隐藏自动选择目录。
	skills := make([]utils.Skill, 0, len(allSkills))
	for _, skill := range allSkills {
		if skill.Enabled == nil || *skill.Enabled {
			skills = append(skills, skill)
		}
	}
	catalog := make([]utils.Skill, 0, len(skills))
	for _, skill := range skills {
		if !skill.DisableModelInvocation {
			catalog = append(catalog, skill)
		}
	}

	tool := SKILLS_TOOL_META
	tool.Description = SKILLS_INTRO + "\n" + renderCatalog(catalog, len(skills))
	tool.Interruptible = ToolInterruptibilityNever
	tool.Run = func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		skillName := ""
		if v, ok := args["skill_name"].(string); ok && strings.TrimSpace(v) != "" {
			skillName = strings.TrimSpace(v)
		}
		group := ""
		if v, ok := args["group"].(string); ok && strings.TrimSpace(v) != "" {
			group = strings.TrimSpace(v)
		}
		if (skillName != "") == (group != "") {
			return nil, util.NewTntError(util.TntErrorReasonInvalidToolArgs,
				"Provide exactly one of `skill_name` (read a skill) or `group` (list a group's skills).")
		}
		entries := skillCatalogEntries(catalog)
		if group != "" {
			expansion, ok := markdown.RenderSkillGroupExpansion(entries, group)
			if !ok {
				names := strings.Join(markdown.SkillGroupNames(entries), ", ")
				if names == "" {
					names = "none"
				}
				return nil, util.NewTntError(util.TntErrorReasonSkillNotFound,
					fmt.Sprintf("Skill group %q not found. Available groups: %s", group, names))
			}
			return expansion, nil
		}
		for _, skill := range skills {
			if skill.Name != skillName {
				continue
			}
			content := []string{
				fmt.Sprintf("<skill_name>%s</skill_name>", skill.Name),
				fmt.Sprintf("<skill_description>%s</skill_description>", skill.Description),
				fmt.Sprintf("<skill_content>%s</skill_content>", skill.Content),
			}
			if len(skill.Files) > 0 {
				content = append(content,
					fmt.Sprintf("<skill_files>%s</skill_files>", strings.Join(skill.Files, ",")),
					fmt.Sprintf("<other_instructions>Use the %s tool to access skill files as needed.</other_instructions>", readFileTool.Name))
			}
			return strings.Join(content, "\n"), nil
		}
		available := make([]string, 0, len(skills))
		for _, skill := range skills {
			available = append(available, skill.Name)
		}
		list := strings.Join(available, ", ")
		if list == "" {
			list = "none"
		}
		return nil, util.NewTntError(util.TntErrorReasonSkillNotFound,
			fmt.Sprintf("Skill %q not found. Available skills: %s", skillName, list))
	}
	tool.Preprocess = func(args map[string]any) (PreprocessToolCallResult, error) {
		group, _ := args["group"].(string)
		skillName, _ := args["skill_name"].(string)
		content := fmt.Sprintf("Reading skill: %s", skillName)
		if group != "" {
			content = fmt.Sprintf("Listing skill group: %s", group)
		}
		return PreprocessToolCallResult{
			Args:    args,
			Preview: []ToolCallPreview{{Type: "text", Content: content}},
		}, nil
	}
	return tool
}

// BuildImportSkillPrompt 生成导入技能的代理提示词。
func BuildImportSkillPrompt(identifier string) string {
	return fmt.Sprintf(`
# Overview

The user wants to import skills.

User-provided skill identifier:
%s

# Guidelines
- There can be multiple skills in a single repository.
- Use the available tools to fetch content and write files. When you are done, briefly summarize which skill you imported and where you saved it.
- Use the "AskQuestion" tool where required to clarify with the user.

# Process:

**Identifier can either be a URL or a skill name**

- If it looks like a URL (for example, it starts with http:// or https://), open that URL and inspect its contents to find the code or files that define the skill. 
- If the URL is a GitHub repository, look for the skills folder. There can be multiple skills within subdirectories.
- If it looks like a skill name, you should search for the most relevant open-source skill or repository that matches the skill identifier.
- Ask questions to the user to clarify which skill they are referring to if there are multiple options in your findings.

**Create the skill files**

- The skills should be created under the directory: ~/.tnt/skills/<skill-name>
- The subdirectory name should match the name of the skill directory in the fetched repository.
- The relevant files and folders along with SKILL.md should be present inside the created skill subdirectory.
- If the skill already exists, ask question to the user to clarify whether they want to update it.
- Important: Before writing any files, ask the user if they want to proceed with the import.
`, identifier)
}
