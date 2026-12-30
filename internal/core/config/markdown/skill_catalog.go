// 技能目录渲染：技能过多时按分组折叠，保持提示词缓存前缀稳定。
// 来源：core/config/markdown/skillCatalog.ts
package markdown

import (
	"os"
	"sort"
	"strings"
)

// SkillCatalogEntry 是一条技能目录项。
type SkillCatalogEntry struct {
	Name        string
	Description string
	// Group 是 frontmatter 或插件贡献显式声明的分组。
	Group string
	// GroupDescription 是折叠目录里展示的分组一句话说明。
	GroupDescription string
}

// SkillGroup 是一个分组及其技能。
type SkillGroup struct {
	Name        string
	Description string
	Skills      []SkillCatalogEntry
}

// SkillGroupThreshold 是开始折叠的阈值：8 个技能约 550 tokens 描述。
const SkillGroupThreshold = 8

// SkillDescriptionMaxChars 是单条技能描述进入目录的字符上限（约 384 tokens）。
const SkillDescriptionMaxChars = 1536

// DefaultContextWindowTokens 是宿主未提供模型上下文窗口时的兜底值。
const DefaultContextWindowTokens = 200000

// SkillCatalogBudgetChars 按上下文窗口的 1% 计算技能目录字符预算（1 token 约 4 字符）。
// 目录是工具 schema 的一部分，无上限时几百个技能就能吃掉提示词前缀缓存的价值。
func SkillCatalogBudgetChars(contextWindowTokens int) int {
	if contextWindowTokens <= 0 {
		contextWindowTokens = DefaultContextWindowTokens
	}
	return contextWindowTokens * 4 / 100
}

// truncateRunes 按字符截断并加省略号，避免把多字节字符切成两半。
func truncateRunes(text string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	if max == 1 {
		return "…"
	}
	return string(runes[:max-1]) + "…"
}

// SkillGroupsEnv 是关闭分组的开关环境变量名。
const SkillGroupsEnv = "TNT_SKILL_GROUPS"

// SkillGroupsEnabled 判断是否启用分组；TNT_SKILL_GROUPS=0/false/off/no 关闭。
// env 为 nil 时读取进程环境。
func SkillGroupsEnabled(env map[string]string) bool {
	raw := os.Getenv(SkillGroupsEnv)
	if env != nil {
		raw = env[SkillGroupsEnv]
	}
	raw = strings.ToLower(strings.TrimSpace(raw))
	return raw != "0" && raw != "false" && raw != "off" && raw != "no"
}

// ShouldGroupSkills 判断在 enabled 开关下是否需要折叠。
func ShouldGroupSkills(skills []SkillCatalogEntry, enabled bool) bool {
	return enabled && len(skills) > SkillGroupThreshold
}

// GroupSkills 按确定顺序分组：分组按名称排序，组内技能按名称排序，
// 保证同一技能集合的目录文本字节级稳定；未分组的技能归入 "general"。
func GroupSkills(skills []SkillCatalogEntry) []SkillGroup {
	order := make([]string, 0)
	byName := make(map[string]*SkillGroup)
	for _, skill := range skills {
		name := strings.TrimSpace(skill.Group)
		if name == "" {
			name = "general"
		}
		group, ok := byName[name]
		if !ok {
			group = &SkillGroup{Name: name}
			byName[name] = group
			order = append(order, name)
		}
		if group.Description == "" && strings.TrimSpace(skill.GroupDescription) != "" {
			group.Description = strings.TrimSpace(skill.GroupDescription)
		}
		group.Skills = append(group.Skills, skill)
	}
	groups := make([]SkillGroup, 0, len(order))
	for _, name := range order {
		group := byName[name]
		sort.SliceStable(group.Skills, func(i, j int) bool {
			return compareNames(group.Skills[i].Name, group.Skills[j].Name) < 0
		})
		groups = append(groups, *group)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		return compareNames(groups[i].Name, groups[j].Name) < 0
	})
	return groups
}

// compareNames 近似 JS localeCompare 的确定性比较（ASCII 场景逐字节一致）。
func compareNames(a, b string) int {
	return strings.Compare(a, b)
}

func renderFullList(skills []SkillCatalogEntry) string {
	var builder strings.Builder
	for _, skill := range skills {
		builder.WriteString("\nname: " + skill.Name + "\ndescription: " + truncateRunes(skill.Description, SkillDescriptionMaxChars) + "\n")
	}
	return builder.String()
}

// renderBudgetedList 在字符预算内列出技能：每条描述先按上限截断，超出总预算的
// 技能只保留名字，告诉模型可按名字直接读取，目录本身不会无限膨胀。
func renderBudgetedList(skills []SkillCatalogEntry, budgetChars int) string {
	if budgetChars <= 0 {
		return renderFullList(skills)
	}
	var builder strings.Builder
	omitted := make([]string, 0)
	for _, skill := range skills {
		entry := "\nname: " + skill.Name + "\ndescription: " + truncateRunes(skill.Description, SkillDescriptionMaxChars) + "\n"
		if builder.Len()+len(entry) > budgetChars {
			omitted = append(omitted, skill.Name)
			continue
		}
		builder.WriteString(entry)
	}
	if len(omitted) > 0 {
		builder.WriteString("\nSkills left out to stay within the catalog budget (read one by name when the task matches): " + strings.Join(omitted, ", ") + "\n")
	}
	return builder.String()
}

// RenderSkillCatalog 生成追加到 skills 工具描述后的目录文本；预算为 0 表示不限制。
// expandHint 只在折叠时出现，告诉模型如何展开分组。
func RenderSkillCatalog(skills []SkillCatalogEntry, grouped bool, expandHint string) string {
	return RenderSkillCatalogWithBudget(skills, grouped, expandHint, 0)
}

// RenderSkillCatalogWithBudget 是带字符预算的目录渲染；上下文窗口的 1% 由调用方换算后传入。
func RenderSkillCatalogWithBudget(skills []SkillCatalogEntry, grouped bool, expandHint string, budgetChars int) string {
	if !grouped {
		return renderBudgetedList(skills, budgetChars)
	}
	groups := GroupSkills(skills)
	lines := make([]string, 0, len(groups))
	for _, group := range groups {
		summary := ""
		if group.Description != "" {
			summary = " — " + truncateRunes(group.Description, SkillDescriptionMaxChars)
		}
		members := make([]string, 0, len(group.Skills))
		for _, skill := range group.Skills {
			members = append(members, skill.Name)
		}
		lines = append(lines, "- group \""+group.Name+"\" ("+itoa(len(group.Skills))+" skills)"+summary+". Members: "+strings.Join(members, ", "))
	}
	return "\nSkills are grouped to keep this catalog small. " + expandHint + "\n" + strings.Join(lines, "\n") + "\n"
}

// RenderSkillGroupExpansion 返回某个分组的完整名称/描述列表，
// 未知分组返回 (\"\", false) 让调用方报告可用分组名。
func RenderSkillGroupExpansion(skills []SkillCatalogEntry, groupName string) (string, bool) {
	for _, group := range GroupSkills(skills) {
		if group.Name == groupName {
			return "Skills in group \"" + group.Name + "\":" + renderFullList(group.Skills), true
		}
	}
	return "", false
}

// SkillGroupNames 返回全部分组名（按排序后的顺序）。
func SkillGroupNames(skills []SkillCatalogEntry) []string {
	groups := GroupSkills(skills)
	names := make([]string, 0, len(groups))
	for _, group := range groups {
		names = append(names, group.Name)
	}
	return names
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	var digits [20]byte
	pos := len(digits)
	for value > 0 {
		pos--
		digits[pos] = byte('0' + value%10)
		value /= 10
	}
	if negative {
		pos--
		digits[pos] = '-'
	}
	return string(digits[pos:])
}
