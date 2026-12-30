// 缓存边界测试：稳定段排在易变段前面，稳定前缀不随运行期信息变化。
package prompt

import (
	"strings"
	"testing"
)

func cacheBoundaryInput() SystemMessageAssemblyInput {
	return SystemMessageAssemblyInput{
		Mode:            "plan",
		Format:          "json",
		Headless:        true,
		Profile:         ProfileDebug,
		BaseText:        "BASE",
		EnvironmentText: "ENV-ONE",
		OutputStyle:     &OutputStyleText{Name: "terse", Prompt: "STYLE"},
		RuleSources:     []RuleSource{{ID: "userRules:rule", Text: "RULE-ONE"}},
	}
}

func TestSystemMessageCacheBoundary(t *testing.T) {
	sections := BuildSystemMessageSections(cacheBoundaryInput())
	boundary := CacheBoundaryIndex(sections)
	if boundary == 0 || boundary == len(sections) {
		t.Fatalf("boundary = %d of %d sections, want stable and volatile partials", boundary, len(sections))
	}
	for i, section := range sections {
		if i < boundary && section.Volatile {
			t.Errorf("volatile section %q before cache boundary", section.Name)
		}
		if i >= boundary && !section.Volatile {
			t.Errorf("stable section %q after cache boundary", section.Name)
		}
	}

	full := JoinSystemMessageSections(sections)
	if StablePrefixText(sections)+VolatileSuffixText(sections) != full {
		t.Error("stable prefix plus volatile suffix must equal the whole prompt")
	}
	if !strings.HasPrefix(full, StablePrefixText(sections)) {
		t.Error("stable prefix must be the start of the prompt")
	}

	changed := cacheBoundaryInput()
	changed.EnvironmentText = "ENV-TWO"
	changed.RuleSources = []RuleSource{{ID: "userRules:rule", Text: "RULE-TWO"}}
	if StablePrefixText(sections) != StablePrefixText(BuildSystemMessageSections(changed)) {
		t.Error("volatile changes must not alter the stable cache prefix")
	}
}
