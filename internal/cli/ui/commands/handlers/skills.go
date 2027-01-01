// /skills 与 /import-skill 处理器：列出、启停、按名运行技能，并打印技能扫描
// 警告（同名被覆盖、目录外链入）；/import-skill 生成导入技能的指令文本。
//
// 来源：extensions/cli/src/ui/commands/handlers/skills.ts
package handlers

import (
	"strings"

	cliutils "github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// cmdGray / cmdMagenta 对应 chalk.gray（90）与 chalk.magenta（35）。
func cmdGray(text string) string    { return cmdAnsi("90", "39", text) }
func cmdMagenta(text string) string { return cmdAnsi("35", "39", text) }

func findSkill(skills []utils.Skill, requested string) *utils.Skill {
	for i := range skills {
		skill := &skills[i]
		if utils.GetSkillSlashCommandName(*skill) == requested ||
			strings.ToLower(strings.TrimSpace(skill.Name)) == requested {
			return skill
		}
	}
	return nil
}

// skillLabel 返回技能名，外加从不进入模型目录的技能的标记。
func skillLabel(skill utils.Skill) string {
	name := cmdCyan(skill.Name)
	if skill.DisableModelInvocation {
		return name + " " + cmdMagenta("["+i18n.T("skills.explicitOnly", nil)+"]")
	}
	return name
}

// diagnosticLines 打印技能扫描的问题：被同名覆盖或被链接到技能目录外。
// 两者仍能解析，因此是警告，放在用户查看有哪些技能的地方。
func diagnosticLines(diagnostics []utils.SkillDiagnostic) []string {
	if len(diagnostics) == 0 {
		return nil
	}
	lines := make([]string, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		if diagnostic.Kind == "duplicate" {
			lines = append(lines, cmdYellow(i18n.T("skills.duplicateDiagnostic", map[string]any{
				"name":   diagnostic.Name,
				"winner": diagnostic.WinnerPath,
				"loser":  diagnostic.LoserPath,
			})))
			continue
		}
		lines = append(lines, cmdYellow(i18n.T("skills.symlinkDiagnostic", map[string]any{
			"name":   diagnostic.Name,
			"path":   diagnostic.Path,
			"target": diagnostic.Target,
		})))
	}
	out := []string{"", cmdBold(i18n.T("skills.diagnosticsHeader", nil))}
	return append(out, lines...)
}

// HandleSkills 处理 /skills [list|enable|disable|<name>]。
func HandleSkills(args []string) SlashCommandResult {
	loaded := utils.LoadMarkdownSkills()
	allSkills := loaded.Skills
	diagnostics := loaded.Diagnostics
	skills := make([]utils.Skill, 0, len(allSkills))
	for _, skill := range allSkills {
		if skill.Enabled == nil || *skill.Enabled {
			skills = append(skills, skill)
		}
	}
	warnings := diagnosticLines(diagnostics)

	// 先处理管理动词：`list` 连已禁用的技能也显示（裸列表是可运行集合），
	// enable/disable 写加载器与 Skills 工具读取的同一状态文件。
	verb := ""
	if len(args) > 0 {
		verb = strings.ToLower(strings.TrimSpace(args[0]))
	}
	if verb == "enable" || verb == "disable" {
		requested := strings.ToLower(strings.TrimSpace(strings.Join(args[1:], " ")))
		if requested == "" {
			key := "skills.disableUsage"
			if verb == "enable" {
				key = "skills.enableUsage"
			}
			return SlashCommandResult{Exit: false, Output: cmdYellow(i18n.T(key, nil))}
		}
		match := findSkill(allSkills, requested)
		if match == nil || match.AbsolutePath == "" {
			return SlashCommandResult{Exit: false, Output: cmdRed(i18n.T("skills.notFound", map[string]any{"name": requested}))}
		}
		utils.SetSkillEnabled(match.AbsolutePath, verb == "enable")
		key := "skills.disabledDone"
		if verb == "enable" {
			key = "skills.enabledDone"
		}
		return SlashCommandResult{Exit: false, Output: i18n.T(key, map[string]any{"name": match.Name})}
	}
	if verb == "list" {
		if len(allSkills) == 0 {
			return SlashCommandResult{Exit: false, Output: cmdYellow(i18n.T("skills.none", nil))}
		}
		lines := make([]string, 0, len(allSkills))
		for _, skill := range allSkills {
			stateKey := "plugin.stateEnabled"
			if skill.Enabled != nil && !*skill.Enabled {
				stateKey = "plugin.stateDisabled"
			}
			lines = append(lines, skillLabel(skill)+" ["+i18n.T(stateKey, nil)+"] - "+skill.Description+" "+cmdGray("("+skill.Path+")"))
		}
		out := []string{cmdBold(i18n.T("skills.header", nil)), ""}
		out = append(out, lines...)
		out = append(out, warnings...)
		return SlashCommandResult{Exit: false, Output: strings.Join(out, "\n")}
	}

	// "/skills <name>" 运行技能，与裸 "/<name>" 的分发路径一致。
	requested := strings.ToLower(strings.TrimSpace(strings.Join(args, " ")))
	if requested != "" {
		match := findSkill(skills, requested)
		if match != nil {
			return SlashCommandResult{NewInput: cliutils.BuildSkillInvocationInput(match.Name)}
		}
		return SlashCommandResult{Exit: false, Output: cmdRed(i18n.T("skills.unknown", map[string]any{"name": requested}))}
	}

	hint := cmdGray(i18n.T("skills.typeToUse", nil))
	if len(skills) == 0 {
		out := []string{cmdYellow(i18n.T("skills.none", nil)), hint}
		out = append(out, warnings...)
		return SlashCommandResult{Exit: false, Output: strings.Join(out, "\n")}
	}

	header := cmdBold(i18n.T("skills.header", nil))
	lines := make([]string, 0, len(skills))
	for _, skill := range skills {
		lines = append(lines, skillLabel(skill)+" - "+skill.Description+" "+cmdGray("("+skill.Path+")"))
	}
	out := []string{header, ""}
	out = append(out, lines...)
	out = append(out, "", hint)
	out = append(out, warnings...)
	return SlashCommandResult{Exit: false, Output: strings.Join(out, "\n")}
}

// HandleImportSkill 处理 /import-skill <url-or-name>。
func HandleImportSkill(args []string) SlashCommandResult {
	query := strings.TrimSpace(strings.Join(args, " "))
	if query == "" {
		return SlashCommandResult{Exit: false, Output: cmdYellow(i18n.T("skills.importUsage", nil))}
	}
	return SlashCommandResult{NewInput: tools.BuildImportSkillPrompt(query)}
}
