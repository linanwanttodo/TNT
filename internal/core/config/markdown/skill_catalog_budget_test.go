// 技能目录预算测试：描述按上限截断，目录总长受上下文窗口 1% 预算约束。
package markdown

import (
	"strings"
	"testing"
)

func TestSkillCatalogBudget(t *testing.T) {
	if got := SkillCatalogBudgetChars(200000); got != 8000 {
		t.Errorf("200k window budget = %d, want 8000", got)
	}
	if got := SkillCatalogBudgetChars(0); got != 8000 {
		t.Errorf("fallback budget = %d, want 8000", got)
	}

	long := strings.Repeat("x", SkillDescriptionMaxChars+500)
	skills := []SkillCatalogEntry{
		{Name: "one", Description: long},
		{Name: "two", Description: "short"},
	}
	catalog := RenderSkillCatalogWithBudget(skills, false, "", SkillCatalogBudgetChars(200000))
	if strings.Contains(catalog, long) {
		t.Error("long description should be truncated")
	}
	if !strings.Contains(catalog, "name: one") || !strings.Contains(catalog, "name: two") {
		t.Errorf("catalog should keep every skill name:\n%s", catalog)
	}

	tiny := RenderSkillCatalogWithBudget([]SkillCatalogEntry{
		{Name: "one", Description: "first"},
		{Name: "two", Description: "second"},
	}, false, "", 60)
	if !strings.Contains(tiny, "name: one") {
		t.Errorf("first skill should fit the small budget:\n%s", tiny)
	}
	if !strings.Contains(tiny, "Skills left out") || !strings.Contains(tiny, "two") {
		t.Errorf("omitted skills should be named:\n%s", tiny)
	}
}
