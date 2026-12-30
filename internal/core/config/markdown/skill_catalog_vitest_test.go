// 技能目录分组与渲染测试。
//
// 来源：core/config/markdown/skillCatalog.vitest.ts
package markdown

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

var wordTokenPattern = regexp.MustCompile(`[A-Za-z0-9_]+|[^\sA-Za-z0-9_]`)

// approxTokens 近似 js-tiktoken 的 gpt-4 分词器：按词/符号计数。
// shortcut: js-tiktoken 属 JS 依赖，Go 侧未引入；只用于比较折叠前后的相对长度。
func approxTokens(text string) int {
	return len(wordTokenPattern.FindAllString(text, -1))
}

// makeSkills 生成接近真实安装技能的条目（每条含触发句与范围说明）。
func makeSkills(count int, groups []string) []SkillCatalogEntry {
	skills := make([]SkillCatalogEntry, 0, count)
	for i := 0; i < count; i++ {
		group := groups[i%len(groups)]
		skills = append(skills, SkillCatalogEntry{
			Name: fmt.Sprintf("skill-%02d", i),
			Description: fmt.Sprintf(
				"Use this skill whenever the user wants to work with topic %d files or tasks, "+
					"including creating, editing, analyzing, converting and validating them. "+
					"Trigger on mentions of topic %d or requests that imply this workflow "+
					"even if not named explicitly. Covers templates, formatting rules, "+
					"common pitfalls and verification steps.", i, i,
			),
			Group:            group,
			GroupDescription: fmt.Sprintf("Skills for %s work", group),
		})
	}
	return skills
}

const testHint = "Call with `group` to expand."

func TestKeepsFullListAtOrBelowThreshold(t *testing.T) {
	skills := makeSkills(8, []string{"docs"})
	if ShouldGroupSkills(skills, true) {
		t.Fatal("8 skills must not be grouped")
	}
	catalog := RenderSkillCatalog(skills, ShouldGroupSkills(skills, true), testHint)
	if !strings.Contains(catalog, "name: skill-00") {
		t.Fatalf("catalog missing skill name: %s", catalog)
	}
	if !strings.Contains(catalog, "description: Use this skill") {
		t.Fatalf("catalog missing description: %s", catalog)
	}
	if strings.Contains(catalog, `group "docs"`) {
		t.Fatalf("catalog must not be folded: %s", catalog)
	}
}

func TestFoldsAboveThresholdIntoOneLinePerGroup(t *testing.T) {
	skills := makeSkills(24, []string{"docs", "code", "data"})
	if !ShouldGroupSkills(skills, true) {
		t.Fatal("24 skills must be grouped")
	}
	catalog := RenderSkillCatalog(skills, true, testHint)
	for _, want := range []string{`- group "code" (8 skills)`, "Skills for code work", "Members: skill-01", testHint} {
		if !strings.Contains(catalog, want) {
			t.Fatalf("catalog missing %q:\n%s", want, catalog)
		}
	}
	if strings.Contains(catalog, "Use this skill whenever") {
		t.Fatalf("folded catalog leaked descriptions:\n%s", catalog)
	}
}

func TestCutsCatalogTokensByMoreThanHalfAtPluginBundleScale(t *testing.T) {
	for _, count := range []int{24, 60} {
		skills := makeSkills(count, []string{"docs", "code", "data", "ops"})
		full := RenderSkillCatalog(skills, false, testHint)
		folded := RenderSkillCatalog(skills, true, testHint)
		if approxTokens(folded) >= approxTokens(full)/2 {
			t.Fatalf("count=%d folded tokens %d not less than half of full %d", count, approxTokens(folded), approxTokens(full))
		}
	}
}

func TestByteStableRegardlessOfInputOrder(t *testing.T) {
	skills := makeSkills(24, []string{"docs", "code", "data"})
	shuffled := make([]SkillCatalogEntry, len(skills))
	for i := range skills {
		shuffled[i] = skills[len(skills)-1-i]
	}
	first := RenderSkillCatalog(skills, true, testHint)
	second := RenderSkillCatalog(shuffled, true, testHint)
	if first != second {
		t.Fatalf("catalog is order dependent:\n%s\n---\n%s", first, second)
	}
	if strings.Contains(first, "Skills in group") {
		t.Fatalf("catalog must not contain expansion text: %s", first)
	}
}

func TestExpandsGroupToFullDescriptions(t *testing.T) {
	skills := makeSkills(24, []string{"docs", "code", "data"})
	expansion, ok := RenderSkillGroupExpansion(skills, "code")
	if !ok {
		t.Fatal("expected group code to expand")
	}
	for _, want := range []string{`Skills in group "code":`, "name: skill-01", "description: Use this skill"} {
		if !strings.Contains(expansion, want) {
			t.Fatalf("expansion missing %q: %s", want, expansion)
		}
	}
	if strings.Contains(expansion, "name: skill-00") {
		t.Fatalf("expansion leaked unrelated skill: %s", expansion)
	}
	if _, ok := RenderSkillGroupExpansion(skills, "nope"); ok {
		t.Fatal("unknown group must not expand")
	}
	names := SkillGroupNames(skills)
	want := []string{"code", "data", "docs"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("group names = %v, want %v", names, want)
	}
}

func TestUngroupedSkillsLandInGeneral(t *testing.T) {
	groups := GroupSkills([]SkillCatalogEntry{
		{Name: "a", Description: "x"},
		{Name: "b", Description: "y", Group: "mine"},
	})
	names := []string{}
	for _, group := range groups {
		names = append(names, group.Name)
	}
	if strings.Join(names, ",") != "general,mine" {
		t.Fatalf("group names = %v", names)
	}
}

func TestCanBeSwitchedOffToRestoreFullList(t *testing.T) {
	if !SkillGroupsEnabled(map[string]string{}) {
		t.Fatal("default must be enabled")
	}
	if SkillGroupsEnabled(map[string]string{SkillGroupsEnv: "0"}) {
		t.Fatal("0 must disable")
	}
	if SkillGroupsEnabled(map[string]string{SkillGroupsEnv: "off"}) {
		t.Fatal("off must disable")
	}
	if !SkillGroupsEnabled(map[string]string{SkillGroupsEnv: "1"}) {
		t.Fatal("1 must enable")
	}
	skills := makeSkills(24, []string{"docs"})
	if ShouldGroupSkills(skills, SkillGroupsEnabled(map[string]string{SkillGroupsEnv: "0"})) {
		t.Fatal("disabled grouping must keep full list")
	}
}
