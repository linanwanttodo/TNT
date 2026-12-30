// 系统提示词分段测试：拼接不发明分隔符、易变标记、变化报告、按标记切回各段、
// 规则来源各自成段、重注入只重述被改的规则、权限模式与 plan 段。
//
// 来源：extensions/cli/src/agent/systemMessage.sections.test.ts
package agent_test

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"

	coreagent "github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
	"github.com/linanwanttodo/TNT/internal/core/stream"
)

func sectionFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(dir, ".global"))
	t.Setenv("HOME", filepath.Join(dir, ".home"))
	writeFileForTest(t, filepath.Join(dir, "AGENTS.md"), "Rules from AGENTS.md:\nCANNED-INSTRUCTION-BODY")
	t.Chdir(dir)
	return dir
}

func sectionText2(name, text string, volatile bool) prompt.SystemMessageSection {
	return prompt.SystemMessageSection{Name: name, Text: text, Volatile: volatile}
}

func TestSystemMessageSections(t *testing.T) {
	t.Run("builds the prefix as parts that survive the join untouched", func(t *testing.T) {
		sectionFixture(t)
		sections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		joined := coreagent.JoinSystemMessageSections(sections)
		if len(sections) == 0 {
			t.Fatal("expected sections")
		}
		parts := make([]string, len(sections))
		for i, part := range sections {
			parts[i] = part.Text
		}
		if joined != strings.Join(parts, "") {
			t.Fatal("join should equal concatenated parts with no separator")
		}
		for _, part := range sections {
			if !strings.Contains(joined, part.Text) {
				t.Errorf("joined missing part %s", part.Name)
			}
		}
		if sections[0].Name != "base" {
			t.Fatalf("first section = %s, want base", sections[0].Name)
		}
	})

	t.Run("keeps the parts a session changes marked as volatile", func(t *testing.T) {
		sectionFixture(t)
		byName := map[string]prompt.SystemMessageSection{}
		for _, part := range coreagent.BuildSystemMessageSections(permissions.PermissionModePlan, nil, nil, true, "") {
			byName[part.Name] = part
		}
		if got, ok := byName["base"]; !ok || got.Volatile {
			t.Error("base should be non-volatile")
		}
		if got, ok := byName["planMode"]; !ok || !got.Volatile {
			t.Error("planMode should be volatile")
		}
		if got, ok := byName["headless"]; !ok || got.Volatile {
			t.Error("headless should be non-volatile")
		}
		if got, ok := byName["userRules"]; !ok || !got.Volatile {
			t.Error("userRules should be volatile")
		}
	})

	t.Run("names the part that moved, and says nothing when none did", func(t *testing.T) {
		previous := []prompt.SystemMessageSection{
			sectionText2("base", "A", true),
			sectionText2("planMode", "P", true),
		}
		identical := []prompt.SystemMessageSection{
			sectionText2("base", "A", true),
			sectionText2("planMode", "P", true),
		}
		if got := coreagent.DescribeSystemMessageChange(previous, identical); got != "" {
			t.Errorf("expected empty, got %q", got)
		}
		if got := coreagent.DescribeSystemMessageChange(previous, []prompt.SystemMessageSection{
			sectionText2("base", "A2", true),
			sectionText2("planMode", "P", true),
		}); got != "base rewritten" {
			t.Errorf("got %q, want base rewritten", got)
		}
		if got := coreagent.DescribeSystemMessageChange(previous, []prompt.SystemMessageSection{
			sectionText2("base", "A", true),
		}); got != "planMode dropped" {
			t.Errorf("got %q, want planMode dropped", got)
		}
		if got := coreagent.DescribeSystemMessageChange([]prompt.SystemMessageSection{
			sectionText2("base", "A", true),
		}, []prompt.SystemMessageSection{
			sectionText2("base", "A", true),
			sectionText2("outputStyle", "S", true),
		}); got != "outputStyle added" {
			t.Errorf("got %q, want outputStyle added", got)
		}
	})

	t.Run("reports the parts in the order the new build has them", func(t *testing.T) {
		change := coreagent.DescribeSystemMessageChange([]prompt.SystemMessageSection{
			sectionText2("userRules", "R", true),
			sectionText2("base", "A", true),
		}, []prompt.SystemMessageSection{
			sectionText2("userRules", "R2", true),
			sectionText2("outputStyle", "S", true),
			sectionText2("base", "A", true),
		})
		if change != "userRules rewritten; outputStyle added" {
			t.Fatalf("change = %q", change)
		}
	})

	t.Run("recovers every part from the text the join produced", func(t *testing.T) {
		sectionFixture(t)
		sections := coreagent.BuildSystemMessageSections(permissions.PermissionModePlan, []string{"Rules from tests."}, func() *config.OutputFormat {
			format := config.OutputFormatJSON
			return &format
		}(), true, "")
		joined := coreagent.JoinSystemMessageSections(sections)
		parts := coreagent.SplitSystemMessageBySections(joined)

		rulesSections := []string{}
		for _, part := range sections {
			if strings.HasPrefix(part.Name, "userRules") {
				rulesSections = append(rulesSections, part.Text)
			}
		}
		if strings.TrimSpace(parts["userRules"]) != strings.TrimSpace(strings.Join(rulesSections, "")) {
			t.Error("userRules block does not match its sources")
		}

		announced := []string{}
		for _, part := range sections {
			if part.Name == "userRules" || !strings.HasPrefix(part.Name, "userRules") {
				announced = append(announced, part.Name)
			}
		}
		sort.Strings(announced)
		keys := make([]string, 0, len(parts))
		for key := range parts {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		if strings.Join(keys, ",") != strings.Join(announced, ",") {
			t.Fatalf("keys = %v, announced = %v", keys, announced)
		}
		for _, name := range announced {
			if name == "userRules" {
				continue
			}
			for _, section := range sections {
				if section.Name == name {
					if strings.TrimSpace(parts[name]) != strings.TrimSpace(section.Text) {
						t.Errorf("part %s mismatch", name)
					}
				}
			}
		}
	})

	t.Run("reads a change back out of the prefix text", func(t *testing.T) {
		text := func(rules string, plan bool) string {
			planPart := ""
			if plan {
				planPart = `<context name="planMode">plan</context>` + "\n"
			}
			return "base\n" + planPart + `<context name="userRules">` + "\n" + rules + "\n</context>"
		}
		if got := coreagent.DescribeSystemMessageTextChange(text("a", true), text("a", true)); got != "" {
			t.Errorf("expected empty, got %q", got)
		}
		if got := coreagent.DescribeSystemMessageTextChange(text("a", true), text("b", true)); got != "userRules rewritten" {
			t.Errorf("got %q, want userRules rewritten", got)
		}
		if got := coreagent.DescribeSystemMessageTextChange(text("a", true), text("a", false)); got != "planMode dropped" {
			t.Errorf("got %q, want planMode dropped", got)
		}
		if got := coreagent.DescribeSystemMessageTextChange(text("a", false), text("a", true)); got != "planMode added" {
			t.Errorf("got %q, want planMode added", got)
		}
	})
}

func TestRuleSourcesAsSeparateSections(t *testing.T) {
	t.Run("emits one section per rule source inside the announced block", func(t *testing.T) {
		sectionFixture(t)
		sections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, []string{"RULE-A", "RULE-B"}, nil, false, "")
		names := make([]string, len(sections))
		for i, section := range sections {
			names[i] = section.Name
		}
		indexOf := func(name string) int {
			for i, candidate := range names {
				if candidate == name {
					return i
				}
			}
			return -1
		}
		for _, want := range []string{"userRules", "userRules:agent:AGENTS.md", "userRules:cli:0", "userRules:cli:1", "userRules:end"} {
			if indexOf(want) < 0 {
				t.Errorf("missing section %s: %v", want, names)
			}
		}
		if indexOf("userRules:end") <= indexOf("userRules:cli:1") {
			t.Error("userRules:end should come after cli:1")
		}
		if indexOf("environment") <= indexOf("userRules:end") {
			t.Error("environment should come after userRules:end")
		}
	})

	t.Run("restates only the edited rule when one source changes", func(t *testing.T) {
		sectionFixture(t)
		before := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, []string{"RULE-A", "RULE-B"}, nil, false, "")
		after := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, []string{"RULE-A", "RULE-B EDITED"}, nil, false, "")
		baselines := stream.CreateSectionBaselines()
		sectionsOf := func(sections []prompt.SystemMessageSection) []stream.SectionInput {
			out := make([]stream.SectionInput, len(sections))
			for i, section := range sections {
				out[i] = stream.SectionInput{ID: section.Name, Text: section.Text}
			}
			return out
		}

		stream.PlanSectionReinjection(stream.PlanSectionReinjectionInput{
			Sections:         sectionsOf(before),
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: true,
		})
		plan := stream.PlanSectionReinjection(stream.PlanSectionReinjectionInput{
			Sections:         sectionsOf(after),
			Baselines:        baselines,
			RetainedHistory:  "",
			ExistingUpdates:  []string{},
			CarriesInHistory: true,
		})

		beforeTexts := make([]string, len(before))
		for i, section := range before {
			beforeTexts[i] = section.Text
		}
		if plan.PrefixText != strings.Join(beforeTexts, "") {
			t.Error("prefix should keep old build byte for byte")
		}
		if len(plan.Appends) != 1 {
			t.Fatalf("appends = %d, want 1", len(plan.Appends))
		}
		if !strings.Contains(plan.Appends[0], "RULE-B EDITED") {
			t.Error("append missing edited rule")
		}
		if strings.Contains(plan.Appends[0], "RULE-A") || strings.Contains(plan.Appends[0], "AGENTS.md") {
			t.Error("append should only carry the edited rule")
		}
		diffs := []stream.SectionReinjectionVerdict{}
		for _, verdict := range plan.PerSection {
			if verdict.Action == "diff" {
				diffs = append(diffs, verdict)
			}
		}
		if len(diffs) != 1 || diffs[0].ID != "userRules:cli:1" {
			t.Fatalf("diffs = %v, want userRules:cli:1", diffs)
		}
	})
}

func TestPermissionModeShareOfThePrefix(t *testing.T) {
	t.Run("adds nothing for auto, so the billed prefix cannot move", func(t *testing.T) {
		sectionFixture(t)
		agentSections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		autoSections := coreagent.BuildSystemMessageSections(permissions.PermissionModeAuto, nil, nil, false, "")
		if len(agentSections) != len(autoSections) {
			t.Fatal("section count moved")
		}
		for i := range agentSections {
			if agentSections[i].Name != autoSections[i].Name || agentSections[i].Text != autoSections[i].Text {
				t.Fatalf("section %d moved", i)
			}
		}
	})

	t.Run("carries the plan text as a volatile section only", func(t *testing.T) {
		sectionFixture(t)
		plan := coreagent.BuildSystemMessageSections(permissions.PermissionModePlan, nil, nil, false, "")
		planSections := []prompt.SystemMessageSection{}
		volatileNames := []string{}
		for _, section := range plan {
			if section.Name == "planMode" {
				planSections = append(planSections, section)
			}
			if !section.Volatile {
				volatileNames = append(volatileNames, section.Name)
			}
		}
		if len(planSections) != 1 || !planSections[0].Volatile {
			t.Fatal("expected one volatile planMode section")
		}
		if strings.Join(volatileNames, ",") != "base" {
			t.Fatalf("non-volatile sections = %v, want [base]", volatileNames)
		}
	})
}
