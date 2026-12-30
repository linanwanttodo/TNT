// 系统提示词组合特征测试：固定环境文本与规则材料，逐字节验证组合顺序与内容。
//
// 来源：extensions/cli/src/agent/systemMessage.characterization.test.ts
package agent_test

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
)

const pinnedEnvironmentText = `
Here is useful information about the environment you are running in:
<env>
Working directory: /tmp/tnt-prompt-audit
Is directory a git repo: false
Platform: linux
OS: TestOS 1.0
Hostname: tnt-test-host
Today's date: 2026-11-06
Local time: 2026-11-06 00:00 (UTC+00:00)
Battery: 73% (charging)
</env>

As you answer the user's questions, you can use the following context:

<context name="gitStatus">This is the git status at the start of the conversation. Note that this status is a snapshot in time, and will not update during the conversation.

Not a git repository
</context>`

const characterizationAgentsLayer = "Rules from AGENTS.md:\nCANNED-INSTRUCTION-BODY"

func rulesBlock(contents []string) string {
	if len(contents) == 0 {
		return ""
	}
	return "\n\n<context name=\"userRules\">\n" + strings.Join(contents, "\n\n") + "\n</context>"
}

func buildPinnedSections(mode, format string, headless bool, profile string, rules []prompt.RuleSource) []prompt.SystemMessageSection {
	return prompt.BuildSystemMessageSections(prompt.SystemMessageAssemblyInput{
		Mode:            mode,
		Format:          format,
		Headless:        headless,
		Profile:         profile,
		BaseText:        prompt.BasePromptText(true),
		EnvironmentText: pinnedEnvironmentText,
		RuleSources:     rules,
	})
}

func standardRuleSources(extra ...string) []prompt.RuleSource {
	sources := []prompt.RuleSource{
		{ID: "userRules:agent:AGENTS.md", Text: characterizationAgentsLayer},
	}
	for index, rule := range extra {
		sources = append(sources, prompt.RuleSource{
			ID:   "userRules:cli:" + itoa(index),
			Text: rule,
		})
	}
	return sources
}

func TestSystemMessageCompositionCharacterization(t *testing.T) {
	t.Run("default mode composes base, rules and environment", func(t *testing.T) {
		actual := prompt.ConstructSystemMessage(prompt.SystemMessageAssemblyInput{
			Mode:            "default",
			BaseText:        prompt.BasePromptText(true),
			EnvironmentText: pinnedEnvironmentText,
			RuleSources:     standardRuleSources(),
		})
		want := prompt.BasePromptText(true) +
			rulesBlock([]string{prompt.RulesPreamble, characterizationAgentsLayer}) +
			pinnedEnvironmentText
		if actual != want {
			t.Error("default composition differs")
		}
	})

	t.Run("plan mode inserts the plan text between base and environment", func(t *testing.T) {
		actual := prompt.ConstructSystemMessage(prompt.SystemMessageAssemblyInput{
			Mode:            "plan",
			BaseText:        prompt.BasePromptText(true),
			EnvironmentText: pinnedEnvironmentText,
			RuleSources:     standardRuleSources(),
		})
		want := prompt.BasePromptText(true) +
			prompt.PlanModeText +
			rulesBlock([]string{prompt.RulesPreamble, characterizationAgentsLayer}) +
			pinnedEnvironmentText
		if actual != want {
			t.Error("plan composition differs")
		}
	})

	t.Run("a non-default profile inserts its text when the mode is not plan", func(t *testing.T) {
		actual := prompt.ConstructSystemMessage(prompt.SystemMessageAssemblyInput{
			Mode:            "default",
			Profile:         "debug",
			BaseText:        prompt.BasePromptText(true),
			EnvironmentText: pinnedEnvironmentText,
			RuleSources:     standardRuleSources(),
		})
		want := prompt.BasePromptText(true) +
			prompt.ProfileSection("debug") +
			rulesBlock([]string{prompt.RulesPreamble, characterizationAgentsLayer}) +
			pinnedEnvironmentText
		if actual != want {
			t.Error("profile composition differs")
		}
	})

	t.Run("headless and json add their clauses in order", func(t *testing.T) {
		actual := prompt.ConstructSystemMessage(prompt.SystemMessageAssemblyInput{
			Mode:            "default",
			Format:          "json",
			Headless:        true,
			BaseText:        prompt.BasePromptText(true),
			EnvironmentText: pinnedEnvironmentText,
			RuleSources:     standardRuleSources(),
		})
		sections := buildPinnedSections("default", "json", true, "", standardRuleSources())
		headlessText, jsonText := "", ""
		for _, section := range sections {
			if section.Name == "headless" {
				headlessText = section.Text
			}
			if section.Name == "jsonOutput" {
				jsonText = section.Text
			}
		}
		want := prompt.BasePromptText(true) +
			headlessText + jsonText +
			rulesBlock([]string{prompt.RulesPreamble, characterizationAgentsLayer}) +
			pinnedEnvironmentText
		if actual != want {
			t.Error("headless/json composition differs")
		}
		for _, wantClause := range []string{
			"IMPORTANT: You are running in headless mode. Provide only the final answer, including findings, verification results and blockers when relevant. Omit progress commentary and private reasoning.",
			"IMPORTANT: You are operating in JSON output mode. Your final response MUST be valid JSON that can be parsed by JSON.parse().",
		} {
			if !strings.Contains(actual, wantClause) {
				t.Errorf("actual missing %q", wantClause)
			}
		}
	})

	t.Run("rule material renders as the closing userRules block", func(t *testing.T) {
		actual := prompt.ConstructSystemMessage(prompt.SystemMessageAssemblyInput{
			Mode:            "default",
			BaseText:        prompt.BasePromptText(true),
			EnvironmentText: pinnedEnvironmentText,
			RuleSources:     standardRuleSources("RULE-ONE"),
		})
		want := prompt.BasePromptText(true) +
			rulesBlock([]string{prompt.RulesPreamble, characterizationAgentsLayer, "RULE-ONE"}) +
			pinnedEnvironmentText
		if actual != want {
			t.Error("rule material composition differs")
		}
	})

	t.Run("every section composes into the whole in build order", func(t *testing.T) {
		format := "json"
		_ = format
		sections := buildPinnedSections("plan", "json", true, "", standardRuleSources("RULE-ONE"))
		names := make([]string, len(sections))
		for i, part := range sections {
			names[i] = part.Name
		}
		wantNames := []string{
			"base", "headless", "jsonOutput", "planMode", "userRules",
			"userRules:agent:AGENTS.md", "userRules:cli:0", "userRules:end", "environment",
		}
		if strings.Join(names, ",") != strings.Join(wantNames, ",") {
			t.Fatalf("section names = %v\nwant %v", names, wantNames)
		}
		joined := prompt.JoinSystemMessageSections(sections)
		headlessText, jsonText := "", ""
		for _, section := range sections {
			if section.Name == "headless" {
				headlessText = section.Text
			}
			if section.Name == "jsonOutput" {
				jsonText = section.Text
			}
		}
		want := prompt.BasePromptText(true) + headlessText + jsonText + prompt.PlanModeText +
			rulesBlock([]string{prompt.RulesPreamble, characterizationAgentsLayer, "RULE-ONE"}) +
			pinnedEnvironmentText
		if joined != want {
			t.Error("joined composition differs")
		}
	})
}

func TestSectionRegistryGuards(t *testing.T) {
	t.Run("refuses duplicate ids, empty ids, and undeclared kinds", func(t *testing.T) {
		definition := func(id string, kind prompt.SectionKind) prompt.SectionDefinition {
			return prompt.SectionDefinition{ID: id, Kind: kind}
		}
		if _, err := prompt.CreateSectionRegistry([]prompt.SectionDefinition{
			definition("one", prompt.SectionKindStable),
			definition("one", prompt.SectionKindStable),
		}); err == nil || !strings.Contains(err.Error(), "Duplicate system message section id: one") {
			t.Errorf("duplicate id error = %v", err)
		}
		if _, err := prompt.CreateSectionRegistry([]prompt.SectionDefinition{
			definition("", prompt.SectionKindStable),
		}); err == nil || !strings.Contains(err.Error(), "empty id") {
			t.Errorf("empty id error = %v", err)
		}
		if _, err := prompt.CreateSectionRegistry([]prompt.SectionDefinition{
			definition("one", prompt.SectionKind("mutable")),
		}); err == nil || !strings.Contains(err.Error(), "unknown kind") {
			t.Errorf("unknown kind error = %v", err)
		}
	})

	t.Run("builds every definition under its own id, in registry order", func(t *testing.T) {
		sections := buildPinnedSections("plan", "json", true, "review", standardRuleSources("RULE-ONE"))
		registryIDs := []string{}
		for _, definition := range prompt.SectionRegistry() {
			registryIDs = append(registryIDs, definition.ID)
		}
		cursor := 0
		seen := map[string]struct{}{}
		for _, section := range sections {
			owner := section.Name
			found := false
			for _, id := range registryIDs {
				if id == section.Name {
					found = true
					break
				}
			}
			if !found {
				if parts := strings.SplitN(section.Name, ":", 2); len(parts) > 0 {
					owner = parts[0]
				}
			}
			at := -1
			for index, id := range registryIDs {
				if id == owner {
					at = index
					break
				}
			}
			if at < cursor {
				t.Fatalf("section %s out of registry order (%d < %d)", section.Name, at, cursor)
			}
			cursor = at
			if at < 0 {
				t.Fatalf("section %s has no registry owner", section.Name)
			}
			if _, dup := seen[section.Name]; dup {
				t.Fatalf("duplicate section name %s", section.Name)
			}
			seen[section.Name] = struct{}{}
		}
	})
}

func TestBaseClauseTextByteStable(t *testing.T) {
	base := prompt.BasePromptText(true)
	if base != llm.TNTAgentSystemPrompt+llm.TNTMemoryClause {
		t.Fatal("base text should be the pinned agent prompt plus memory clause")
	}
	if !strings.HasPrefix(base, "You are an agent in TNT.") {
		t.Fatal("base text should start with the TNT agent intro")
	}
	if !strings.Contains(base, "# When rules conflict") || !strings.Contains(base, "# Memory") {
		t.Fatal("base text missing key sections")
	}
	// 环境输入渲染的确定性由 prompt 层单测覆盖；这里只确认快照常量本身的形状。
	if !strings.Contains(pinnedEnvironmentText, "Battery: 73% (charging)") {
		t.Fatal("fixture env missing battery")
	}
}
