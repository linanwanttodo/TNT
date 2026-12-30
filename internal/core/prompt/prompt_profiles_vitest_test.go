// 提示词画像的单元测试（翻译自 core/prompt/promptProfiles.vitest.ts）。
package prompt

import (
	"strings"
	"testing"
)

func TestPromptProfiles(t *testing.T) {
	if got := ProfileSection(ProfileDefault); got != "" {
		t.Errorf("default = %q", got)
	}
	if got := ProfileSection(ProfilePlan); got != PlanModeText || !strings.Contains(got, "Plan Mode") {
		t.Errorf("plan = %q", got)
	}
	debug := ProfileSection(ProfileDebug)
	for _, want := range []string{"debugging turn", "Find the cause before proposing a fix", "reproduction command"} {
		if !strings.Contains(debug, want) {
			t.Errorf("debug missing %q", want)
		}
	}
	review := ProfileSection(ProfileReview)
	for _, want := range []string{
		"Findings come first",
		"file and line",
		"If nothing is wrong",
		"not an implementation task",
		"declarations, dependencies, configuration and callers",
		"missing evidence from a confirmed defect",
		"do not certify the entire project",
		"Do not modify files unless the user requests fixes",
	} {
		if !strings.Contains(review, want) {
			t.Errorf("review missing %q", want)
		}
	}
	for _, profile := range PromptProfiles {
		if !IsPromptProfile(profile) {
			t.Errorf("%s should be recognized", profile)
		}
	}
	if IsPromptProfile("debugging") || IsPromptProfile("") {
		t.Error("unknown profiles must be rejected")
	}
}
