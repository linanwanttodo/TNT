// 结构性检查：规则来源顺序、段 id 空间、模板残留、英文约束、概念唯一性与
// 提示词/工具目录耦合。
//
// 来源：extensions/cli/src/agent/promptAudit/structure.ts
package promptaudit

import (
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/prompt"
)

func categoryFor(source prompt.RuleSource, categories []RuleSourceCategory) *RuleSourceCategory {
	for index := range categories {
		if categories[index].Pattern.MatchString(source.ID) {
			return &categories[index]
		}
	}
	return nil
}

// AssertRuleSourceOrder 把 RULES_PREAMBLE 承诺的顺序与加载器产出的顺序对照检查；
// 前言从未提到的分类不能排在前言提到的分类之前。
func AssertRuleSourceOrder(sources []prompt.RuleSource, preamble string, categories []RuleSourceCategory) []Failure {
	failures := []Failure{}
	flat := Normalize(preamble)
	observed := []struct {
		id string
		at int
	}{}

	for index, source := range sources {
		category := categoryFor(source, categories)
		if category == nil {
			failures = append(failures, Failure{
				ID:      "rules-preamble-matches-loader",
				Kind:    FailureSourceKind,
				Section: "userRules",
				Detail:  `rule source "` + source.ID + `" matches no category the preamble can describe`,
				Hint:    "Add the source to a category in promptAudit/clauses.ts and to RULES_PREAMBLE.",
			})
			continue
		}
		observed = append(observed, struct {
			id string
			at int
		}{id: category.ID, at: index})
		if category.Preamble == "" {
			continue
		}
		if NeedleIndex(flat, category.Preamble) < 0 {
			failures = append(failures, Failure{
				ID:      "rules-preamble-matches-loader",
				Kind:    FailurePreambleMissing,
				Section: "userRules",
				Detail:  `RULES_PREAMBLE never names the "` + category.Preamble + `" source the loader emitted`,
				Hint:    "Declare every loaded source in RULES_PREAMBLE so the model knows the load order.",
			})
		}
	}

	actualIDs := []string{}
	for _, entry := range observed {
		if len(actualIDs) == 0 || actualIDs[len(actualIDs)-1] != entry.id {
			actualIDs = append(actualIDs, entry.id)
		}
	}
	present := map[string]struct{}{}
	for _, id := range actualIDs {
		present[id] = struct{}{}
	}
	expected := []RuleSourceCategory{}
	for _, category := range categories {
		if _, ok := present[category.ID]; ok {
			expected = append(expected, category)
		}
	}
	expectedIDs := make([]string, len(expected))
	for i, category := range expected {
		expectedIDs[i] = category.ID
	}
	for index, id := range actualIDs {
		if index >= len(expectedIDs) || id != expectedIDs[index] {
			failures = append(failures, Failure{
				ID:      "rules-preamble-matches-loader",
				Kind:    FailureSourceOrder,
				Section: "userRules",
				Detail:  "loader emitted " + strings.Join(actualIDs, " -> ") + "; the declared order is " + strings.Join(expectedIDs, " -> "),
				Hint:    "The loader order and RULES_PREAMBLE are one contract; change both or neither.",
			})
			break
		}
	}

	cursor := -1
	for _, category := range expected {
		if category.Preamble == "" {
			continue
		}
		at := NeedleIndex(flat, category.Preamble)
		if at < cursor {
			failures = append(failures, Failure{
				ID:      "rules-preamble-matches-loader",
				Kind:    FailurePreambleOrder,
				Section: "userRules",
				Detail:  `RULES_PREAMBLE names "` + category.Preamble + `" out of the order the loader uses`,
				Hint:    "Match the sentence to collectSharedRuleSources, not the other way round.",
			})
			break
		}
		cursor = at
	}

	return failures
}

// AssertSectionIdSpace 检查注册表契约：构建出的段要宣告它所属的注册 id，
// 因为变更报告按 id 寻址；每个注册 id 都要有段标记。
func AssertSectionIdSpace(sections []prompt.SystemMessageSection, registryIDs, markerNames []string) []Failure {
	failures := []Failure{}
	contains := func(values []string, target string) bool {
		for _, value := range values {
			if value == target {
				return true
			}
		}
		return false
	}
	for _, section := range sections {
		owned := section.Name == "base" || contains(registryIDs, section.Name)
		if !owned {
			for _, id := range registryIDs {
				if strings.HasPrefix(section.Name, id+":") {
					owned = true
					break
				}
			}
		}
		if !owned {
			failures = append(failures, Failure{
				ID:      "section-id-space",
				Kind:    FailureSectionID,
				Section: section.Name,
				Detail:  `section "` + section.Name + `" belongs to no registry id, so a change to it has no name in the report`,
				Hint:    `Name a built section after its registry id, or as ${id}:<suffix>.`,
			})
		}
	}
	for _, id := range registryIDs {
		if id == "base" {
			continue
		}
		if !contains(markerNames, id) {
			failures = append(failures, Failure{
				ID:      "section-id-space",
				Kind:    FailureMarkerMissing,
				Section: id,
				Detail:  `no SYSTEM_SECTION_MARKERS entry for registry id "` + id + `"; the prefix cannot be split back into it`,
				Hint:    "Add the marker next to the section text and keep both in step.",
			})
		}
	}
	return failures
}

var residuePatterns = []struct {
	pattern *regexp.Regexp
	label   string
}{
	{regexp.MustCompile(`\{\{`), "{{"},
	{regexp.MustCompile(`\}\}`), "}}"},
	{regexp.MustCompile(`<context name="">`), `<context name="">`},
	{regexp.MustCompile(`\n{3,}`), "three or more newlines"},
}

// AssertNoTemplateResidue 检查模板残留；模板残留每轮都会被计费，
// 所以在这里拦住而不是交给评审。base 段豁免连续换行：它的字节由指纹套件冻结。
func AssertNoTemplateResidue(sections []prompt.SystemMessageSection) []Failure {
	failures := []Failure{}
	for _, section := range sections {
		for _, entry := range residuePatterns {
			if entry.label == "three or more newlines" && section.Name == "base" {
				continue
			}
			loc := entry.pattern.FindStringIndex(section.Text)
			if loc == nil {
				continue
			}
			failures = append(failures, Failure{
				ID:      "no-template-residue",
				Kind:    FailureResidue,
				Section: section.Name,
				Detail:  "template residue found: " + entry.label,
				Excerpt: ExcerptOf(sliceAround(section.Text, loc[0], 60, 120)),
				Hint:    "Prompt text is billed on every session; remove the leftover before shipping it.",
			})
		}
	}
	return failures
}

var cjkRe = regexp.MustCompile(`[\x{3040}-\x{30ff}\x{3400}-\x{4dbf}\x{4e00}-\x{9fff}\x{ac00}-\x{d7af}\x{ff00}-\x{ffef}]`)

// AssertPromptIsEnglish 检查提示词正文保持英文；面向用户的 CJK 文案应走 t()。
// 用户规则文本属于用户自己，不做检查。
func AssertPromptIsEnglish(sections []prompt.SystemMessageSection, names ...[]string) []Failure {
	checkedNames := []string{"base", "planMode", "promptProfile", "headless", "jsonOutput"}
	if len(names) > 0 && names[0] != nil {
		checkedNames = names[0]
	}
	allowed := map[string]struct{}{}
	for _, name := range checkedNames {
		allowed[name] = struct{}{}
	}
	failures := []Failure{}
	for _, section := range sections {
		if _, ok := allowed[section.Name]; !ok {
			continue
		}
		loc := cjkRe.FindStringIndex(section.Text)
		if loc == nil {
			continue
		}
		match := cjkRe.FindString(section.Text)
		failures = append(failures, Failure{
			ID:      "prompt-is-english",
			Kind:    FailureLanguage,
			Section: section.Name,
			Detail:  `CJK text in the English prompt: "` + match + `"`,
			Excerpt: ExcerptOf(sliceAround(section.Text, loc[0], 60, 120)),
			Hint:    "UI copy goes through i18n; the shared prompt stays English.",
		})
	}
	return failures
}

// AssertNoDuplicateDefinitions 检查同一规则是否在多个段里被重复定义。
func AssertNoDuplicateDefinitions(sections []prompt.SystemMessageSection, groups []ConceptGroup) []Failure {
	failures := []Failure{}
	for _, group := range groups {
		holders := []string{}
		for _, section := range sections {
			flat := Normalize(section.Text)
			for _, needle := range group.Needles {
				if NeedleIndex(flat, needle) >= 0 {
					holders = append(holders, section.Name)
					break
				}
			}
		}
		if len(holders) > 1 {
			failures = append(failures, Failure{
				ID:      "no-duplicate-definition",
				Kind:    FailureDuplicate,
				Section: strings.Join(holders, ", "),
				Detail:  "the same rule is defined in " + itoa(len(holders)) + " sections (" + strings.Join(holders, ", ") + ")",
				Hint:    group.Why,
			})
		}
	}
	return failures
}

// AssertPromptToolCoupling 检查提示词提到的工具在工具目录里存在且工具消息描述了它。
func AssertPromptToolCoupling(products AuditProducts, toolNames, mentioned []string, toolsMessage string) []Failure {
	failures := []Failure{}
	baseText, _ := SectionText(products, "base")
	base := Normalize(baseText)
	tools := Normalize(toolsMessage)
	containsToolName := func(name string) bool {
		for _, candidate := range toolNames {
			if candidate == name {
				return true
			}
		}
		return false
	}
	for _, name := range mentioned {
		if NeedleIndex(base, name+" tool") < 0 {
			failures = append(failures, Failure{
				ID:      "skills-tool-coupling",
				Kind:    FailureTool,
				Section: "base",
				Detail:  `the base text no longer names "` + name + ` tool"; update the coupling table with it`,
				Hint:    "Either restore the mention or drop the entry in promptAudit/clauses.ts.",
			})
			continue
		}
		if !containsToolName(name) {
			failures = append(failures, Failure{
				ID:      "skills-tool-coupling",
				Kind:    FailureTool,
				Section: "base",
				Detail:  "the base text names the " + name + " tool but the tool catalog does not carry it",
				Hint:    "A prompt may only name a tool the request can actually offer.",
			})
		}
		if NeedleIndex(tools, name) < 0 {
			failures = append(failures, Failure{
				ID:      "skills-tool-coupling",
				Kind:    FailureTool,
				Section: "tools",
				Detail:  "the tools message does not define " + name + " although the prompt tells the model to call it",
				Hint:    "Keep the base text and generateToolsSystemMessage's input in step.",
			})
		}
	}
	return failures
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	digits := [20]byte{}
	position := len(digits)
	for value > 0 {
		position--
		digits[position] = byte('0' + value%10)
		value /= 10
	}
	if negative {
		position--
		digits[position] = '-'
	}
	return string(digits[position:])
}
